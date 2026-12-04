//go:build integration

package integration

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sigaziev/agents-chat-pos/internal/capability"
	"github.com/sigaziev/agents-chat-pos/internal/gateway"
	"github.com/sigaziev/agents-chat-pos/internal/id"
	posnats "github.com/sigaziev/agents-chat-pos/internal/nats"
	"github.com/sigaziev/agents-chat-pos/internal/persona"
	"github.com/sigaziev/agents-chat-pos/internal/policy"
	"github.com/sigaziev/agents-chat-pos/internal/postgres"
	posruntime "github.com/sigaziev/agents-chat-pos/internal/runtime"
	"github.com/sigaziev/agents-chat-pos/internal/workflow"
)

func TestPostgresWorkflow_LeaseRecoveryAndCompletion(t *testing.T) {
	ctx := context.Background()
	pool := testDatabase(t, ctx)
	seedRuntime(t, ctx, pool)
	registry := capability.NewRegistry()
	if err := registry.Put(capability.Capability{ID: "test.echo", Version: "1", Status: capability.StatusAvailable}); err != nil {
		t.Fatal(err)
	}
	repository := workflow.NewPostgresRepository(pool)
	coordinator := workflow.NewCoordinator(repository, registry, policy.New(policy.Rule{ID: "allow", ActorPattern: "*", CapabilityPattern: "*", ActionPattern: "*", Effect: policy.Allow, MaxRiskLevel: 4}))
	invocations := posruntime.NewPostgresInvocationStore(pool, 4)
	coordinator.SetInvocationStarter(invocations)
	run, _, err := coordinator.StartRun("00000000000000000000000000000001", "integration", "tester", "integration-once", workflow.Plan{Steps: []workflow.PlannedStep{{ID: id.New(), Name: "echo", Type: "test.echo", ActorID: "generalist", RequiredCapability: "test.echo"}}})
	if err != nil {
		t.Fatal(err)
	}
	current, err := repository.Get(run.WorkspaceID, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	step := firstStep(current)
	if step.Status != workflow.StepRunning {
		t.Fatalf("step status=%v", step.Status)
	}
	invocationID := step.Attempts[0].InvocationID
	first, err := invocations.Claim(ctx, invocationID, "worker-one", 20*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	second, err := invocations.Claim(ctx, invocationID, "worker-two", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	result := workflow.InvocationResult{InvocationID: invocationID, RunID: run.ID, StepID: step.ID}
	if err := invocations.Complete(ctx, invocationID, first.LeaseToken, "succeeded", result); err == nil {
		t.Fatal("stale worker committed after lease loss")
	}
	if err := invocations.Complete(ctx, invocationID, second.LeaseToken, "succeeded", result); err != nil {
		t.Fatal(err)
	}
	if err := coordinator.HandleInvocationResult(workflow.InvocationResult{InvocationID: invocationID, RunID: run.ID, StepID: step.ID}); err != nil {
		t.Fatal(err)
	}
	finished, err := repository.Get(run.WorkspaceID, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if finished.Status != workflow.RunSucceeded {
		t.Fatalf("run status=%v", finished.Status)
	}
}

func TestJetStream_RedeliversUnackedJob(t *testing.T) {
	url := os.Getenv("POS_TEST_NATS_URL")
	if url == "" {
		t.Skip("POS_TEST_NATS_URL is not set")
	}
	bus, err := posnats.Open(url)
	if err != nil {
		t.Fatal(err)
	}
	defer bus.Close()
	if err := bus.EnsureStreams(); err != nil {
		t.Fatal(err)
	}
	subject := "pos.job.actor.0"
	if err := bus.Publish(subject, []byte("job")); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	deliveries := 0
	err = bus.Consume(ctx, posnats.ConsumerConfig{Stream: "POS_JOBS", Subject: subject, Durable: "integration-redelivery", Batch: 1, AckWait: 50 * time.Millisecond, MaxDeliver: 3}, func(context.Context, string, []byte) error {
		deliveries++
		if deliveries == 1 {
			return errors.New("simulated crash")
		}
		cancel()
		return nil
	})
	if err != nil && !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if deliveries < 2 {
		t.Fatalf("deliveries=%d, want redelivery", deliveries)
	}
}

func TestPostgresConversationAndPersonas_PersistIdentity(t *testing.T) {
	ctx := context.Background()
	pool := testDatabase(t, ctx)
	seedRuntime(t, ctx, pool)
	workspaceID := "00000000000000000000000000000001"
	resolver := gateway.NewPostgresResolver(pool, workspaceID, "telegram-user")
	identity := gateway.Identity{Provider: "telegram", ProviderAccountID: "finance", ExternalUserID: "42", ExternalChatID: "-100", ExternalThreadID: "7", ConversationMode: "group"}
	resolvedWorkspace, userRef, err := resolver.Resolve(ctx, identity, "finance-advisor")
	if err != nil {
		t.Fatal(err)
	}
	if resolvedWorkspace != workspaceID || userRef != "telegram-user" {
		t.Fatalf("binding=%s/%s", resolvedWorkspace, userRef)
	}
	store := persona.NewPostgresStore(pool)
	spec := persona.DefaultTeam()["finance-advisor"]
	if err := store.PutSpec(spec); err != nil {
		t.Fatal(err)
	}
	if err := store.BindActor(workspaceID, "finance-advisor", spec.ID, spec.Version); err != nil {
		t.Fatal(err)
	}
	actor, err := store.GetActor(workspaceID, "finance-advisor")
	if err != nil || actor.Spec.Role != "finance" {
		t.Fatalf("actor=%#v err=%v", actor, err)
	}
}

func TestPostgresGatewayDelivery_NilArtifactsPersistAsEmptyArray(t *testing.T) {
	ctx := context.Background()
	pool := testDatabase(t, ctx)
	state := gateway.NewPostgresState(pool)
	identity := gateway.Identity{
		Provider:          "dev",
		ProviderAccountID: "routine",
		ExternalUserID:    "integration-user",
		ExternalChatID:    "integration-chat",
		ConversationMode:  "private",
	}
	key := "integration-gateway-" + id.New()
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM gateway_deliveries WHERE provider=$1 AND provider_account_id=$2 AND idempotency_key=$3`, identity.Provider, identity.ProviderAccountID, key)
	})

	if _, duplicate, err := state.BeginOutbound(ctx, identity, "routine complete", nil, key); err != nil {
		t.Fatal(err)
	} else if duplicate {
		t.Fatal("new delivery reported as duplicate")
	}

	var artifactCount int
	if err := pool.QueryRow(ctx, `SELECT cardinality(artifact_ids) FROM gateway_deliveries WHERE provider=$1 AND provider_account_id=$2 AND idempotency_key=$3`, identity.Provider, identity.ProviderAccountID, key).Scan(&artifactCount); err != nil {
		t.Fatal(err)
	}
	if artifactCount != 0 {
		t.Fatalf("artifact count=%d, want 0", artifactCount)
	}
}

func testDatabase(t *testing.T, ctx context.Context) *pgxpool.Pool {
	t.Helper()
	databaseURL := os.Getenv("POS_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("POS_TEST_DATABASE_URL is not set")
	}
	pool, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var initialized bool
	if err := pool.QueryRow(ctx, "SELECT to_regclass('public.runs') IS NOT NULL").Scan(&initialized); err != nil {
		t.Fatal(err)
	}
	if !initialized {
		applyMigration(t, ctx, pool, "000001_init.up.sql")
	}
	var conversationsInitialized bool
	if err := pool.QueryRow(ctx, "SELECT to_regclass('public.conversation_bindings') IS NOT NULL").Scan(&conversationsInitialized); err != nil {
		t.Fatal(err)
	}
	if !conversationsInitialized {
		applyMigration(t, ctx, pool, "000002_conversations_personas.up.sql")
	}
	var hardened bool
	if err := pool.QueryRow(ctx, "SELECT to_regclass('public.gateway_deliveries') IS NOT NULL").Scan(&hardened); err != nil {
		t.Fatal(err)
	}
	if !hardened {
		applyMigration(t, ctx, pool, "000003_runtime_hardening.up.sql")
	}
	return pool
}

func applyMigration(t *testing.T, ctx context.Context, pool *pgxpool.Pool, name string) {
	t.Helper()
	migrationPath := filepath.Join("..", "..", "migrations", name)
	migration, err := os.ReadFile(migrationPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(migration)); err != nil {
		t.Fatal(err)
	}
}
func seedRuntime(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	workspaceID := "00000000000000000000000000000001"
	specID := "00000000000000000000000000000002"
	if _, err := pool.Exec(ctx, "INSERT INTO workspaces(id,name) VALUES($1,'integration') ON CONFLICT DO NOTHING", workspaceID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO agent_specs(id,version,name,instructions) VALUES($1,1,'generalist','test') ON CONFLICT DO NOTHING", specID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO agent_instances(workspace_id,actor_id,spec_id,spec_version) VALUES($1,'generalist',$2,1) ON CONFLICT DO NOTHING", workspaceID, specID); err != nil {
		t.Fatal(err)
	}
}
func firstStep(run *workflow.Run) *workflow.Step {
	for _, step := range run.Steps {
		return step
	}
	return nil
}

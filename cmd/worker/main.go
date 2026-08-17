package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	platformconnect "github.com/sigaziev/agents-chat-pos/gen/go/pos/platform/v1/platformv1connect"
	"github.com/sigaziev/agents-chat-pos/internal/artifact"
	"github.com/sigaziev/agents-chat-pos/internal/builtin"
	"github.com/sigaziev/agents-chat-pos/internal/capability"
	"github.com/sigaziev/agents-chat-pos/internal/gateway"
	"github.com/sigaziev/agents-chat-pos/internal/mcp"
	"github.com/sigaziev/agents-chat-pos/internal/memory"
	"github.com/sigaziev/agents-chat-pos/internal/model"
	"github.com/sigaziev/agents-chat-pos/internal/persona"
	"github.com/sigaziev/agents-chat-pos/internal/policy"
	"github.com/sigaziev/agents-chat-pos/internal/postgres"
	agentruntime "github.com/sigaziev/agents-chat-pos/internal/runtime"
	"github.com/sigaziev/agents-chat-pos/internal/scheduler"
	"github.com/sigaziev/agents-chat-pos/internal/security"
	"github.com/sigaziev/agents-chat-pos/internal/workflow"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	pool, err := postgres.Open(ctx, os.Getenv("POS_DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()
	artifacts, err := artifact.NewS3Store(ctx, pool, artifact.S3Config{Endpoint: os.Getenv("POS_ARTIFACT_ENDPOINT"), Region: os.Getenv("POS_ARTIFACT_REGION"), Bucket: os.Getenv("POS_ARTIFACT_BUCKET"), AccessKey: os.Getenv("POS_ARTIFACT_ACCESS_KEY"), SecretKey: os.Getenv("POS_ARTIFACT_SECRET_KEY")})
	if err != nil {
		log.Fatal(err)
	}
	registry, tools := capabilities(pool)
	repository := workflow.NewPostgresRepository(pool)
	coordinator := workflow.NewCoordinator(repository, registry, policy.New(policy.Rule{ID: "allow-low-risk", ActorPattern: "*", CapabilityPattern: "*", ActionPattern: "*", Effect: policy.Allow, MaxRiskLevel: 2}, policy.Rule{ID: "approve-deploy", ActorPattern: "*", CapabilityPattern: "production.deploy", ActionPattern: "production.deploy", Effect: policy.RequireApproval, MaxRiskLevel: 4}))
	invocations := agentruntime.NewPostgresInvocationStore(pool, 16)
	coordinator.SetInvocationStarter(invocations)
	coordinator.SetApprovalAuthorizer(policy.NewPostgresApprovalStore(pool))
	actorAccounts, err := gateway.LoadActorAccounts(os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	dispatcher := gateway.NotificationDispatcher{Sender: gateway.RemoteSender{Client: platformconnect.NewGatewayCommandServiceClient(security.Client(os.Getenv("POS_INTERNAL_AUTH_TOKEN")), valueOr(os.Getenv("POS_GATEWAY_URL"), "http://localhost:8081"))}, ActorAccounts: actorAccounts}
	coordinator.SetNotifier(func(notification workflow.Notification) {
		if err := dispatcher.Handle(ctx, notification); err != nil {
			log.Printf("notification run=%s kind=%s: %v", notification.Run.ID, notification.Kind, err)
		}
	})
	coordinator.SetApprovalNotifier(func(workspaceID, runID, stepID, token, argsHash string) {
		run, getErr := repository.Get(workspaceID, runID)
		if getErr != nil || run.Steps[stepID] == nil {
			return
		}
		if err := dispatcher.Approval(ctx, run, stepID, run.Steps[stepID].ActorID, token, argsHash); err != nil {
			log.Printf("approval notification run=%s: %v", runID, err)
		}
	})
	actors := make(map[string]agentruntime.Actor)
	personaStore := persona.NewPostgresStore(pool)
	memoryStore := memory.NewPostgresStore(pool)
	var chatModel model.Chat
	if os.Getenv("POS_LLM_BASE_URL") != "" || os.Getenv("POS_LLM_MODEL") != "" || os.Getenv("POS_LLM_API_KEY") != "" {
		if os.Getenv("POS_LLM_BASE_URL") == "" || os.Getenv("POS_LLM_MODEL") == "" || os.Getenv("POS_LLM_API_KEY") == "" {
			log.Fatal("POS_LLM_BASE_URL, POS_LLM_MODEL and POS_LLM_API_KEY must be configured together")
		}
		chatModel = model.OpenAICompatible{BaseURL: os.Getenv("POS_LLM_BASE_URL"), Model: os.Getenv("POS_LLM_MODEL"), APIKey: os.Getenv("POS_LLM_API_KEY"), HTTPClient: &http.Client{Timeout: 2 * time.Minute}}
	}
	workspaceID := valueOr(os.Getenv("POS_DEFAULT_WORKSPACE_ID"), "00000000000000000000000000000001")
	persisted, err := personaStore.ListActors(workspaceID)
	if err != nil {
		log.Fatal(err)
	}
	for _, actor := range persisted {
		if actor.Enabled {
			if chatModel != nil {
				actors[actor.ActorID] = agentruntime.ModelPersonaActor{Spec: actor.Spec, Model: chatModel, Memory: memoryStore, MaxContext: 32000}
			} else {
				actors[actor.ActorID] = agentruntime.PersonaActor{Spec: actor.Spec}
			}
		}
	}
	worker := &agentruntime.DurableWorker{ID: valueOr(os.Getenv("POS_WORKER_ID"), "worker-1"), Store: invocations, Coordinator: coordinator, Artifacts: artifacts, Capabilities: tools, Actors: actors, Lease: time.Minute, PollInterval: 100 * time.Millisecond}
	log.Printf("component=worker id=%s actors=%d", worker.ID, len(actors))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, request *http.Request) {
		healthy := pool.Ping(request.Context()) == nil && len(actors) > 0
		status := http.StatusOK
		if !healthy {
			status = http.StatusServiceUnavailable
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"healthy": healthy, "component": "worker", "worker_id": worker.ID, "actor_count": len(actors), "llm": chatModel != nil})
	})
	server := &http.Server{Addr: valueOr(os.Getenv("POS_WORKER_HTTP_ADDR"), ":8083"), Handler: mux, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		if serveErr := server.ListenAndServe(); serveErr != nil && serveErr != http.ErrServerClosed {
			log.Printf("worker health server: %v", serveErr)
			stop()
		}
	}()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	if err := worker.Run(ctx); err != nil && ctx.Err() == nil {
		log.Fatal(err)
	}
}

func capabilities(pool *pgxpool.Pool) (*capability.Registry, mcp.Client) {
	registry, local := capability.NewRegistry(), mcp.NewLocalClient()
	if err := builtin.RegisterCapabilities(registry); err != nil {
		log.Fatal(err)
	}
	builtin.Tools{Pool: pool}.Register(local)
	schedules := scheduler.NewPostgres(pool)
	local.Register("schedule.create", mcp.ToolFunc(func(ctx context.Context, call mcp.Call) (mcp.Result, error) {
		var input struct {
			WorkspaceID  string            `json:"workspace_id"`
			ActorID      string            `json:"actor_id"`
			Goal         string            `json:"goal"`
			FirstAt      string            `json:"first_at"`
			Interval     string            `json:"interval"`
			Timezone     string            `json:"timezone"`
			Conversation map[string]string `json:"conversation"`
		}
		if err := json.Unmarshal(call.Arguments, &input); err != nil {
			return mcp.Result{}, err
		}
		if input.WorkspaceID == "" {
			return mcp.Result{}, errors.New("schedule workspace_id is required")
		}
		interval, err := time.ParseDuration(input.Interval)
		if err != nil || interval <= 0 {
			return mcp.Result{}, errors.New("schedule interval must be a positive Go duration")
		}
		firstAt := time.Now().UTC().Add(interval)
		if input.FirstAt != "" {
			firstAt, err = time.Parse(time.RFC3339, input.FirstAt)
			if err != nil {
				return mcp.Result{}, err
			}
		}
		payload, _ := json.Marshal(scheduler.ScheduledRun{ActorID: input.ActorID, Goal: input.Goal, Conversation: input.Conversation})
		if input.Timezone == "" {
			input.Timezone = valueOr(os.Getenv("POS_DEFAULT_TIMEZONE"), "Europe/Moscow")
		}
		created, err := schedules.EveryInTimezone(ctx, input.WorkspaceID, firstAt, interval, input.Timezone, scheduler.Command{Type: "workflow.start", Payload: payload, IdempotencyKey: call.IdempotencyKey})
		if err != nil {
			return mcp.Result{}, err
		}
		result, _ := json.Marshal(map[string]any{"schedule_id": created.ID, "next_fire_at": created.NextFireAt, "interval": created.RepeatInterval.String(), "timezone": created.Timezone, "message": "Повторяющееся расписание создано."})
		return mcp.Result{Content: result}, nil
	}))
	local.Register("schedule.create_once", mcp.ToolFunc(func(ctx context.Context, call mcp.Call) (mcp.Result, error) {
		var input struct {
			WorkspaceID  string            `json:"workspace_id"`
			ActorID      string            `json:"actor_id"`
			Goal         string            `json:"goal"`
			FirstAt      string            `json:"first_at"`
			Timezone     string            `json:"timezone"`
			Conversation map[string]string `json:"conversation"`
		}
		if err := json.Unmarshal(call.Arguments, &input); err != nil {
			return mcp.Result{}, err
		}
		if input.WorkspaceID == "" || input.ActorID == "" || input.Goal == "" || input.FirstAt == "" {
			return mcp.Result{}, errors.New("one-shot schedule requires workspace_id, actor_id, goal and first_at")
		}
		at, err := time.Parse(time.RFC3339, input.FirstAt)
		if err != nil {
			return mcp.Result{}, err
		}
		if input.Timezone == "" {
			input.Timezone = valueOr(os.Getenv("POS_DEFAULT_TIMEZONE"), "Europe/Moscow")
		}
		payload, _ := json.Marshal(scheduler.ScheduledRun{ActorID: input.ActorID, Goal: input.Goal, Conversation: input.Conversation})
		created, err := schedules.At(ctx, input.WorkspaceID, at, input.Timezone, scheduler.Command{Type: "workflow.start", Payload: payload, IdempotencyKey: call.IdempotencyKey})
		if err != nil {
			return mcp.Result{}, err
		}
		result, _ := json.Marshal(map[string]any{"schedule_id": created.ID, "next_fire_at": created.NextFireAt, "timezone": created.Timezone, "message": "Вечерняя сверка запланирована."})
		return mcp.Result{Content: result}, nil
	}))
	remote, bindings, err := mcp.LoadBindings(os.Getenv("POS_MCP_BINDINGS_JSON"), os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	for _, binding := range bindings {
		risk := binding.RiskLevel
		if risk == 0 {
			risk = 2
		}
		if err := registry.Put(capability.Capability{ID: binding.Capability, Version: "1.0.0", Name: binding.Capability, Status: capability.StatusAvailable, RiskLevel: risk, Source: "mcp"}); err != nil {
			log.Fatal(err)
		}
	}
	return registry, mcp.Router{Local: local, Remote: remote}
}

func valueOr(value, fallback string) string {
	if strings.TrimSpace(value) != "" {
		return value
	}
	return fallback
}

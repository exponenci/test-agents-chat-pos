package gateway

import (
	"context"
	"testing"
	"time"

	"github.com/sigaziev/agents-chat-pos/internal/artifact"
	"github.com/sigaziev/agents-chat-pos/internal/capability"
	"github.com/sigaziev/agents-chat-pos/internal/mcp"
	"github.com/sigaziev/agents-chat-pos/internal/persona"
	"github.com/sigaziev/agents-chat-pos/internal/planner"
	"github.com/sigaziev/agents-chat-pos/internal/policy"
	agentruntime "github.com/sigaziev/agents-chat-pos/internal/runtime"
	"github.com/sigaziev/agents-chat-pos/internal/workflow"
)

type coordinatorController struct {
	coordinator *workflow.Coordinator
	planner     planner.Planner
}

func (c coordinatorController) Start(_ context.Context, workspaceID, _, actorID, goal, key string, identity Identity) (string, bool, error) {
	plan := c.planner
	plan.DefaultActor = actorID
	run, duplicate, err := c.coordinator.StartRunWithOptions(workspaceID, goal, actorID, key, plan.CreatePlan(goal), workflow.StartOptions{Conversation: workflow.ConversationRef{Provider: identity.Provider, ProviderAccountID: identity.ProviderAccountID, ExternalUserID: identity.ExternalUserID, ExternalChatID: identity.ExternalChatID, ExternalThreadID: identity.ExternalThreadID, Mode: identity.ConversationMode}})
	if err != nil {
		return "", false, err
	}
	return run.ID, duplicate, nil
}

func (c coordinatorController) Approve(_ context.Context, workspaceID, runID, stepID, token string) error {
	return c.coordinator.ApproveStepWithToken(workspaceID, runID, stepID, token)
}

func TestTeamFlow_GroupShowsSpecialistsAndChiefSynthesis(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	repository := workflow.NewMemoryRepository()
	registry := capability.NewRegistry()
	if err := registry.Put(capability.Capability{ID: "assistant.respond", Version: "1", Status: capability.StatusAvailable}); err != nil {
		t.Fatal(err)
	}
	coordinator := workflow.NewCoordinator(repository, registry, policy.New(policy.Rule{ID: "allow", ActorPattern: "*", CapabilityPattern: "*", ActionPattern: "*", Effect: policy.Allow, MaxRiskLevel: 4}))
	tools := mcp.NewLocalClient()
	tools.Register("assistant.respond", mcp.ToolFunc(func(context.Context, mcp.Call) (mcp.Result, error) { return mcp.Result{Content: []byte(`{}`)}, nil }))
	runtime := agentruntime.New(artifact.NewMemoryStore(), tools, 16)
	team := persona.DefaultTeam()
	for _, actorID := range []string{"generalist", "finance-advisor", "developer"} {
		runtime.RegisterActor(actorID, agentruntime.PersonaActor{Spec: team[actorID]})
	}
	runtime.OnResult(coordinator.HandleInvocationResult)
	coordinator.SetInvocationStarter(runtime)
	go func() { _ = runtime.RunWorker(ctx, "test-worker") }()

	controller := coordinatorController{coordinator: coordinator, planner: planner.Planner{AvailableActors: []string{"generalist", "finance-advisor", "developer"}}}
	service := New(fixedResolver{}, controller)
	chief, finance, developer := &recordingTransport{}, &recordingTransport{}, &recordingTransport{}
	for _, route := range []struct {
		account, actor string
		transport      Transport
	}{{"chief", "generalist", chief}, {"finance", "finance-advisor", finance}, {"developer", "developer", developer}} {
		if err := service.RegisterRoute("telegram", route.account, route.actor, route.transport); err != nil {
			t.Fatal(err)
		}
	}
	dispatcher := NotificationDispatcher{Sender: service, ActorAccounts: map[string]string{"generalist": "chief", "finance-advisor": "finance", "developer": "developer"}}
	coordinator.SetNotifier(func(notification workflow.Notification) { _ = dispatcher.Handle(ctx, notification) })
	_, err := service.Ingest(ctx, InboundMessage{ExternalMessageID: "1", Identity: Identity{Provider: "telegram", ProviderAccountID: "chief", ExternalUserID: "user", ExternalChatID: "-100", ExternalThreadID: "9", ConversationMode: "group"}, Text: "Give me different opinions from the team"})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for chief.count() < 1 || finance.count() < 1 || developer.count() < 1 {
		if time.Now().After(deadline) {
			t.Fatalf("deliveries chief=%d finance=%d developer=%d", chief.count(), finance.count(), developer.count())
		}
		time.Sleep(time.Millisecond)
	}
	if chief.first().ExternalThreadID != "9" || finance.first().ExternalThreadID != "9" || developer.first().ExternalThreadID != "9" {
		t.Fatal("group topic was not preserved across team replies")
	}
}

package workflow

import (
	"testing"
	"time"

	"github.com/sigaziev/agents-chat-pos/internal/capability"
	"github.com/sigaziev/agents-chat-pos/internal/policy"
)

type immediateStarter struct {
	coordinator *Coordinator
	starts      int
	output      []byte
}

func (s *immediateStarter) Start(request InvocationRequest) (string, bool, error) {
	s.starts++
	go func() {
		_ = s.coordinator.HandleInvocationResult(InvocationResult{InvocationID: request.ID, RunID: request.RunID, StepID: request.StepID, Output: s.output})
	}()
	return request.ID, false, nil
}

func TestCoordinator_NotifiesTerminalRunWithConversation(t *testing.T) {
	repository := NewMemoryRepository()
	registry := capability.NewRegistry()
	if err := registry.Put(capability.Capability{ID: "test", Version: "1", Status: capability.StatusAvailable}); err != nil {
		t.Fatal(err)
	}
	coordinator := NewCoordinator(repository, registry, policy.New(policy.Rule{ID: "allow", ActorPattern: "*", CapabilityPattern: "*", ActionPattern: "*", Effect: policy.Allow, MaxRiskLevel: 4}))
	coordinator.SetInvocationStarter(&immediateStarter{coordinator: coordinator, output: []byte(`{"message":"done"}`)})
	notifications := make(chan Notification, 1)
	coordinator.SetNotifier(func(notification Notification) { notifications <- notification })
	_, _, err := coordinator.StartRunWithOptions("workspace", "goal", "actor", "once", Plan{Steps: []PlannedStep{{ID: "one", Name: "one", ActorID: "actor", RequiredCapability: "test"}}}, StartOptions{Conversation: ConversationRef{Provider: "telegram", ProviderAccountID: "chief", ExternalChatID: "7", Mode: "private"}})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case notification := <-notifications:
		if notification.Kind != NotificationRunSucceeded || notification.Run.Conversation.ProviderAccountID != "chief" || string(notification.Output) != `{"message":"done"}` {
			t.Fatalf("notification=%#v", notification)
		}
	case <-time.After(time.Second):
		t.Fatal("terminal notification was not emitted")
	}
}

func TestCoordinator_CompletesDAGAndDeduplicatesCommand(t *testing.T) {
	repository := NewMemoryRepository()
	registry := capability.NewRegistry()
	if err := registry.Put(capability.Capability{ID: "test", Version: "1", Status: capability.StatusAvailable}); err != nil {
		t.Fatal(err)
	}
	coordinator := NewCoordinator(repository, registry, policy.New(policy.Rule{ID: "allow", ActorPattern: "*", CapabilityPattern: "*", ActionPattern: "*", Effect: policy.Allow, MaxRiskLevel: 4}))
	starter := &immediateStarter{coordinator: coordinator}
	coordinator.SetInvocationStarter(starter)
	plan := Plan{Version: 1, Steps: []PlannedStep{{ID: "one", Name: "one", ActorID: "actor", RequiredCapability: "test"}, {ID: "two", Name: "two", ActorID: "actor", RequiredCapability: "test", DependencyIDs: []string{"one"}}}}
	run, duplicate, err := coordinator.StartRun("workspace", "goal", "user", "command", plan)
	if err != nil || duplicate {
		t.Fatalf("start: duplicate=%v err=%v", duplicate, err)
	}
	deadline := time.Now().Add(time.Second)
	for {
		current, getErr := repository.Get("workspace", run.ID)
		if getErr != nil {
			t.Fatal(getErr)
		}
		if current.Status == RunSucceeded {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("run did not finish: %#v", current)
		}
		time.Sleep(time.Millisecond)
	}
	duplicateRun, duplicate, err := coordinator.StartRun("workspace", "goal", "user", "command", plan)
	if err != nil || !duplicate || duplicateRun.ID != run.ID {
		t.Fatalf("dedupe failed: run=%v duplicate=%v err=%v", duplicateRun, duplicate, err)
	}
}

func TestCoordinator_MissingCapabilityBlocksRun(t *testing.T) {
	repository := NewMemoryRepository()
	coordinator := NewCoordinator(repository, capability.NewRegistry(), policy.New(policy.Rule{ID: "allow", ActorPattern: "*", CapabilityPattern: "*", ActionPattern: "*", Effect: policy.Allow, MaxRiskLevel: 4}))
	run, _, err := coordinator.StartRun("workspace", "goal", "user", "command", Plan{Steps: []PlannedStep{{ID: "one", Name: "one", ActorID: "actor", RequiredCapability: "missing"}}})
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != RunBlocked || run.Metadata["capability_gap"] != "missing" {
		t.Fatalf("unexpected run: %#v", run)
	}
}

func TestCoordinator_UsesRegisteredCapabilityRisk(t *testing.T) {
	repository := NewMemoryRepository()
	registry := capability.NewRegistry()
	if err := registry.Put(capability.Capability{ID: "dangerous", Version: "1", Status: capability.StatusAvailable, RiskLevel: 4}); err != nil {
		t.Fatal(err)
	}
	coordinator := NewCoordinator(repository, registry, policy.New(policy.Rule{ID: "allow-low", ActorPattern: "*", CapabilityPattern: "*", ActionPattern: "*", Effect: policy.Allow, MaxRiskLevel: 2}))
	run, _, err := coordinator.StartRun("workspace", "goal", "user", "risk", Plan{Steps: []PlannedStep{{ID: "one", Name: "one", Type: "dangerous", ActorID: "actor", RequiredCapability: "dangerous", RiskLevel: 0}}})
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != RunFailed || run.Steps["one"].RiskLevel != 4 {
		t.Fatalf("planner lowered registered risk: %#v", run)
	}
}

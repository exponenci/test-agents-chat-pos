package gateway

import (
	"context"
	"sync"
	"testing"
)

type fixedResolver struct{}

func (fixedResolver) Resolve(context.Context, Identity, string) (string, string, error) {
	return "workspace", "user", nil
}

type startedRun struct {
	actorID        string
	idempotencyKey string
	identity       Identity
}

type recordingStarter struct {
	starts    []startedRun
	approvals int
}

func (s *recordingStarter) Start(_ context.Context, _, _, actorID, _, idempotencyKey string, identity Identity) (string, bool, error) {
	s.starts = append(s.starts, startedRun{actorID: actorID, idempotencyKey: idempotencyKey, identity: identity})
	return "run-" + actorID, false, nil
}
func (s *recordingStarter) Approve(context.Context, string, string, string, string) error {
	s.approvals++
	return nil
}

type recordingTransport struct {
	mu         sync.Mutex
	identities []Identity
}

func (t *recordingTransport) Send(_ context.Context, identity Identity, _ string, _ []string, _ string) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.identities = append(t.identities, identity)
	return "sent", nil
}
func (t *recordingTransport) count() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.identities)
}
func (t *recordingTransport) first() Identity {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.identities[0]
}

func TestService_RoutesEachProviderAccountToItsActor(t *testing.T) {
	starter := &recordingStarter{}
	service := New(fixedResolver{}, starter)
	financeTransport := &recordingTransport{}
	routineTransport := &recordingTransport{}
	if err := service.RegisterRoute("telegram", "finance", "finance-advisor", financeTransport); err != nil {
		t.Fatal(err)
	}
	if err := service.RegisterRoute("telegram", "routine", "routine-coach", routineTransport); err != nil {
		t.Fatal(err)
	}

	finance, err := service.Ingest(context.Background(), InboundMessage{ExternalMessageID: "42", Identity: Identity{Provider: "telegram", ProviderAccountID: "finance"}, Text: "budget"})
	if err != nil {
		t.Fatal(err)
	}
	routine, err := service.Ingest(context.Background(), InboundMessage{ExternalMessageID: "42", Identity: Identity{Provider: "telegram", ProviderAccountID: "routine"}, Text: "checklist"})
	if err != nil {
		t.Fatal(err)
	}
	if finance.ActorID != "finance-advisor" || routine.ActorID != "routine-coach" {
		t.Fatalf("actors = %q, %q", finance.ActorID, routine.ActorID)
	}
	if finance.DeliveryID == routine.DeliveryID {
		t.Fatal("message IDs from different bots were deduplicated together")
	}
	if len(starter.starts) != 2 || starter.starts[0].actorID != "finance-advisor" || starter.starts[1].actorID != "routine-coach" {
		t.Fatalf("starts = %#v", starter.starts)
	}

	duplicate, err := service.Ingest(context.Background(), InboundMessage{ExternalMessageID: "42", Identity: Identity{Provider: "telegram", ProviderAccountID: "finance"}, Text: "budget"})
	if err != nil {
		t.Fatal(err)
	}
	if !duplicate.Duplicate || len(starter.starts) != 2 {
		t.Fatalf("duplicate = %#v, starts = %d", duplicate, len(starter.starts))
	}

	identity := Identity{Provider: "telegram", ProviderAccountID: "routine", ExternalChatID: "7"}
	if _, err := service.Send(context.Background(), identity, "hello", nil, "once"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Send(context.Background(), identity, "hello", nil, "once"); err != nil {
		t.Fatal(err)
	}
	if routineTransport.count() != 1 || financeTransport.count() != 0 {
		t.Fatalf("routine sends=%d finance sends=%d", routineTransport.count(), financeTransport.count())
	}
}

func TestService_RejectsUnregisteredProviderAccount(t *testing.T) {
	service := New(fixedResolver{}, &recordingStarter{})
	_, err := service.Ingest(context.Background(), InboundMessage{ExternalMessageID: "1", Identity: Identity{Provider: "telegram", ProviderAccountID: "unknown"}, Text: "hello"})
	if err == nil {
		t.Fatal("unregistered bot was accepted")
	}
}

func TestService_ApprovalCommandTargetsExistingRun(t *testing.T) {
	starter := &recordingStarter{}
	service := New(fixedResolver{}, starter)
	if err := service.RegisterRoute("telegram", "chief", "generalist", &recordingTransport{}); err != nil {
		t.Fatal(err)
	}
	result, err := service.Ingest(context.Background(), InboundMessage{ExternalMessageID: "10", Identity: Identity{Provider: "telegram", ProviderAccountID: "chief"}, Text: "/approve run step token"})
	if err != nil {
		t.Fatal(err)
	}
	if starter.approvals != 1 || len(starter.starts) != 0 || result.RunID != "run" {
		t.Fatalf("approvals=%d starts=%d result=%#v", starter.approvals, len(starter.starts), result)
	}
}

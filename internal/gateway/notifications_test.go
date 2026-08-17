package gateway

import (
	"context"
	"testing"

	"github.com/sigaziev/agents-chat-pos/internal/workflow"
)

type sentMessage struct {
	identity Identity
	text     string
}
type messageRecorder struct{ messages []sentMessage }

func (r *messageRecorder) Send(_ context.Context, identity Identity, text string, _ []string, _ string) (string, error) {
	r.messages = append(r.messages, sentMessage{identity: identity, text: text})
	return "delivery", nil
}

func TestNotificationDispatcher_GroupSpecialistSpeaksThroughOwnBot(t *testing.T) {
	recorder := &messageRecorder{}
	dispatcher := NotificationDispatcher{Sender: recorder, ActorAccounts: map[string]string{"finance-advisor": "finance"}}
	run := &workflow.Run{ID: "run", CreatedBy: "generalist", Conversation: workflow.ConversationRef{Provider: "telegram", ProviderAccountID: "chief", ExternalChatID: "-100", ExternalThreadID: "8", Mode: "group"}}
	err := dispatcher.Handle(context.Background(), workflow.Notification{Kind: workflow.NotificationStepSucceeded, Run: run, StepID: "opinion", ActorID: "finance-advisor", Output: []byte(`{"message":"Finance opinion"}`)})
	if err != nil {
		t.Fatal(err)
	}
	if len(recorder.messages) != 1 || recorder.messages[0].identity.ProviderAccountID != "finance" || recorder.messages[0].identity.ExternalThreadID != "8" {
		t.Fatalf("messages=%#v", recorder.messages)
	}
}

func TestNotificationDispatcher_PrivateUsesOriginAndSuppressesIntermediateSteps(t *testing.T) {
	recorder := &messageRecorder{}
	dispatcher := NotificationDispatcher{Sender: recorder, ActorAccounts: map[string]string{"finance-advisor": "finance"}}
	run := &workflow.Run{ID: "run", Conversation: workflow.ConversationRef{Provider: "telegram", ProviderAccountID: "chief", ExternalChatID: "7", Mode: "private"}}
	if err := dispatcher.Handle(context.Background(), workflow.Notification{Kind: workflow.NotificationStepSucceeded, Run: run, ActorID: "finance-advisor", Output: []byte(`{"message":"draft"}`)}); err != nil {
		t.Fatal(err)
	}
	if err := dispatcher.Handle(context.Background(), workflow.Notification{Kind: workflow.NotificationRunSucceeded, Run: run, ActorID: "generalist", Output: []byte(`{"message":"final"}`)}); err != nil {
		t.Fatal(err)
	}
	if len(recorder.messages) != 1 || recorder.messages[0].identity.ProviderAccountID != "chief" || recorder.messages[0].text != "final" {
		t.Fatalf("messages=%#v", recorder.messages)
	}
}

package gateway

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
)

type devTestResolver struct{}

func (devTestResolver) Resolve(context.Context, Identity, string) (string, string, error) {
	return "workspace", "user", nil
}

func TestDevHandler_ExercisesDistinctBotRoute(t *testing.T) {
	starter := &recordingStarter{}
	service := New(devTestResolver{}, starter)
	transport := NewDevTransport()
	if err := service.RegisterRoute("dev", "finance", "finance-advisor", transport); err != nil {
		t.Fatal(err)
	}
	handler := DevHandler{Service: service, Transport: transport}
	req := httptest.NewRequest("POST", "/dev/messages/finance", strings.NewReader(`{"message_id":"1","text":"plan my budget"}`))
	req.SetPathValue("bot_id", "finance")
	response := httptest.NewRecorder()
	handler.Ingest(response, req)
	if response.Code != 200 {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if len(starter.starts) != 1 || starter.starts[0].actorID != "finance-advisor" {
		t.Fatalf("starts=%+v", starter.starts)
	}
	if _, err := service.Send(context.Background(), Identity{Provider: "dev", ProviderAccountID: "finance", ExternalChatID: "dev-chat"}, "done", nil, "result:1"); err != nil {
		t.Fatal(err)
	}
	if got := transport.Deliveries(); len(got) != 1 || got[0].ProviderAccount != "finance" {
		t.Fatalf("deliveries=%+v", got)
	}
}

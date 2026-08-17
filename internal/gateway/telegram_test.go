package gateway

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTelegramWebhook_BindsUpdateToConfiguredBot(t *testing.T) {
	starter := &recordingStarter{}
	service := New(fixedResolver{}, starter)
	if err := service.RegisterRoute("telegram", "therapist", "therapist", &recordingTransport{}); err != nil {
		t.Fatal(err)
	}
	handler := TelegramWebhook{Service: service, ProviderAccountID: "therapist", Secret: "webhook-secret"}
	body := []byte(`{"update_id":1,"message":{"message_id":9,"text":"I need to talk","from":{"id":4},"chat":{"id":5}}}`)
	request := httptest.NewRequest(http.MethodPost, "/telegram/webhook/therapist", bytes.NewReader(body))
	request.Header.Set("X-Telegram-Bot-Api-Secret-Token", "webhook-secret")
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if len(starter.starts) != 1 || starter.starts[0].actorID != "therapist" {
		t.Fatalf("starts = %#v", starter.starts)
	}
}

func TestTelegramWebhook_RejectsWrongBotSecret(t *testing.T) {
	service := New(fixedResolver{}, &recordingStarter{})
	handler := TelegramWebhook{Service: service, ProviderAccountID: "therapist", Secret: "right"}
	request := httptest.NewRequest(http.MethodPost, "/telegram/webhook/therapist", bytes.NewReader([]byte(`{}`)))
	request.Header.Set("X-Telegram-Bot-Api-Secret-Token", "wrong")
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d", response.Code)
	}
}

func TestTelegramWebhook_PreservesGroupTopic(t *testing.T) {
	starter := &recordingStarter{}
	service := New(fixedResolver{}, starter)
	if err := service.RegisterRoute("telegram", "developer", "developer", &recordingTransport{}); err != nil {
		t.Fatal(err)
	}
	handler := TelegramWebhook{Service: service, ProviderAccountID: "developer", Secret: "secret"}
	body := []byte(`{"update_id":1,"message":{"message_id":9,"message_thread_id":12,"text":"review","from":{"id":4},"chat":{"id":-100,"type":"supergroup"}}}`)
	request := httptest.NewRequest(http.MethodPost, "/telegram/webhook/developer", bytes.NewReader(body))
	request.Header.Set("X-Telegram-Bot-Api-Secret-Token", "secret")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d", response.Code)
	}
	identity := starter.starts[0].identity
	if identity.ConversationMode != "group" || identity.ExternalThreadID != "12" {
		t.Fatalf("identity=%#v", identity)
	}
}

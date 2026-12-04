package gateway

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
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

func TestInboundFromTelegramUpdate_MapsPrivateMessage(t *testing.T) {
	update := TelegramUpdate{UpdateID: 7, Message: &TelegramMessage{MessageID: 19, Text: "hello", From: TelegramUser{ID: 3}, Chat: TelegramChat{ID: 4, Type: "private"}}}
	message, ok := InboundFromTelegramUpdate(update, "chief")
	if !ok || message.ExternalMessageID != "19" || message.Identity.ProviderAccountID != "chief" || message.Identity.ConversationMode != "private" {
		t.Fatalf("message = %#v, ok = %t", message, ok)
	}
}

func TestTelegramGroupFilter_AcceptsOnlyMentionOrReply(t *testing.T) {
	filter := TelegramGroupFilter{Mode: "mentioned", Username: "Chief_Bot", BotUserID: 11}
	plain := TelegramUpdate{Message: &TelegramMessage{Text: "hello everyone", Chat: TelegramChat{Type: "group"}}}
	mentioned := TelegramUpdate{Message: &TelegramMessage{Text: "please help @chief_bot", Chat: TelegramChat{Type: "group"}}}
	reply := TelegramUpdate{Message: &TelegramMessage{Text: "continue", Chat: TelegramChat{Type: "group"}, ReplyTo: &TelegramMessage{From: TelegramUser{ID: 11}}}}
	if filter.Accept(plain) || !filter.Accept(mentioned) || !filter.Accept(reply) {
		t.Fatal("unexpected Telegram group filtering")
	}
}

func TestTelegramGetMe_RedactsTokenFromTransportErrors(t *testing.T) {
	const token = "secret-bot-token"
	client := &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
		return nil, &url.Error{Op: "Post", URL: "https://api.telegram.org/bot" + token + "/getMe", Err: errors.New("offline")}
	})}
	_, err := TelegramGetMe(context.Background(), token, client)
	if err == nil || strings.Contains(err.Error(), token) {
		t.Fatalf("error leaks token: %v", err)
	}
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }

package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

type TelegramTransport struct {
	Token      string
	HTTPClient *http.Client
}

func (t TelegramTransport) Send(ctx context.Context, identity Identity, text string, _ []string, idempotencyKey string) (string, error) {
	if t.Token == "" {
		return "", errors.New("telegram token is not configured")
	}
	client := t.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	payload, _ := json.Marshal(map[string]any{"chat_id": identity.ExternalChatID, "text": text})
	var body map[string]any
	_ = json.Unmarshal(payload, &body)
	if identity.ExternalThreadID != "" {
		threadID, err := strconv.ParseInt(identity.ExternalThreadID, 10, 64)
		if err != nil {
			return "", errors.New("invalid Telegram thread ID")
		}
		body["message_thread_id"] = threadID
	}
	payload, _ = json.Marshal(body)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.telegram.org/bot"+t.Token+"/sendMessage", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", idempotencyKey)
	response, err := client.Do(request)
	if err != nil {
		// url.Error can contain the request URL, including the bot token.
		return "", errors.New("Telegram API request failed")
	}
	defer response.Body.Close()
	var result struct {
		OK     bool `json:"ok"`
		Result struct {
			MessageID int64 `json:"message_id"`
		} `json:"result"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		return "", err
	}
	if response.StatusCode/100 != 2 || !result.OK {
		return "", fmt.Errorf("telegram send failed: %s", result.Description)
	}
	return strconv.FormatInt(result.Result.MessageID, 10), nil
}

type TelegramWebhook struct {
	Service           *Service
	ProviderAccountID string
	Secret            string
	Limiter           RateLimiter
	GroupFilter       TelegramGroupFilter
}

type TelegramUser struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
}

type TelegramChat struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
}

type TelegramMessage struct {
	MessageID       int64            `json:"message_id"`
	MessageThreadID int64            `json:"message_thread_id"`
	Text            string           `json:"text"`
	From            TelegramUser     `json:"from"`
	Chat            TelegramChat     `json:"chat"`
	ReplyTo         *TelegramMessage `json:"reply_to_message"`
}

// TelegramUpdate is the subset of a Telegram update consumed by the Gateway.
// It is shared by HTTPS webhooks and local long polling.
type TelegramUpdate struct {
	UpdateID int64            `json:"update_id"`
	Message  *TelegramMessage `json:"message"`
}

// TelegramGroupFilter constrains a bot in a shared group to explicit user
// intent. "mentioned" prevents every persona from answering every message;
// "all" is an opt-in discussion-room mode.
type TelegramGroupFilter struct {
	Mode      string
	Username  string
	BotUserID int64
}

func (f TelegramGroupFilter) Accept(update TelegramUpdate) bool {
	if update.Message == nil || update.Message.Chat.Type == "private" || f.Mode == "" || f.Mode == "all" {
		return true
	}
	if f.Mode != "mentioned" {
		return false
	}
	if f.BotUserID != 0 && update.Message.ReplyTo != nil && update.Message.ReplyTo.From.ID == f.BotUserID {
		return true
	}
	username := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(f.Username)), "@")
	if username == "" {
		return false
	}
	return strings.Contains(strings.ToLower(update.Message.Text), "@"+username)
}

// InboundFromTelegramUpdate converts a supported update into the provider-
// independent ingress command. Unsupported update kinds are ignored.
func InboundFromTelegramUpdate(update TelegramUpdate, providerAccountID string) (InboundMessage, bool) {
	if update.Message == nil || update.Message.Text == "" {
		return InboundMessage{}, false
	}
	mode := "group"
	if update.Message.Chat.Type == "private" {
		mode = "private"
	}
	threadID := ""
	if update.Message.MessageThreadID != 0 {
		threadID = strconv.FormatInt(update.Message.MessageThreadID, 10)
	}
	message := InboundMessage{ExternalMessageID: strconv.FormatInt(update.Message.MessageID, 10), Identity: Identity{Provider: "telegram", ProviderAccountID: providerAccountID, ExternalUserID: strconv.FormatInt(update.Message.From.ID, 10), ExternalChatID: strconv.FormatInt(update.Message.Chat.ID, 10), ExternalThreadID: threadID, ConversationMode: mode}, Text: update.Message.Text}
	if update.Message.ReplyTo != nil {
		message.ReplyToExternalMessageID = strconv.FormatInt(update.Message.ReplyTo.MessageID, 10)
	}
	return message, true
}

func (h TelegramWebhook) ServeHTTP(w http.ResponseWriter, request *http.Request) {
	if request.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if h.Secret != "" && request.Header.Get("X-Telegram-Bot-Api-Secret-Token") != h.Secret {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var update TelegramUpdate
	if err := json.NewDecoder(http.MaxBytesReader(w, request.Body, 1<<20)).Decode(&update); err != nil {
		http.Error(w, "invalid update", http.StatusBadRequest)
		return
	}
	if !h.GroupFilter.Accept(update) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	message, ok := InboundFromTelegramUpdate(update, h.ProviderAccountID)
	if !ok {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if h.Limiter != nil && !h.Limiter.Allow(h.ProviderAccountID+":"+message.Identity.ExternalChatID) {
		http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
		return
	}
	result, err := h.Service.Ingest(request.Context(), message)
	if err != nil {
		http.Error(w, "ingest failed", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}

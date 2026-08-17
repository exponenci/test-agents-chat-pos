package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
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
		return "", err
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
	var update struct {
		UpdateID int64 `json:"update_id"`
		Message  *struct {
			MessageID       int64  `json:"message_id"`
			MessageThreadID int64  `json:"message_thread_id"`
			Text            string `json:"text"`
			From            struct {
				ID int64 `json:"id"`
			} `json:"from"`
			Chat struct {
				ID   int64  `json:"id"`
				Type string `json:"type"`
			} `json:"chat"`
			ReplyTo *struct {
				MessageID int64 `json:"message_id"`
			} `json:"reply_to_message"`
		} `json:"message"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, request.Body, 1<<20)).Decode(&update); err != nil {
		http.Error(w, "invalid update", http.StatusBadRequest)
		return
	}
	if update.Message == nil || update.Message.Text == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if h.Limiter != nil && !h.Limiter.Allow(h.ProviderAccountID+":"+strconv.FormatInt(update.Message.Chat.ID, 10)) {
		http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
		return
	}
	mode := "group"
	if update.Message.Chat.Type == "private" {
		mode = "private"
	}
	threadID := ""
	if update.Message.MessageThreadID != 0 {
		threadID = strconv.FormatInt(update.Message.MessageThreadID, 10)
	}
	message := InboundMessage{ExternalMessageID: strconv.FormatInt(update.Message.MessageID, 10), Identity: Identity{Provider: "telegram", ProviderAccountID: h.ProviderAccountID, ExternalUserID: strconv.FormatInt(update.Message.From.ID, 10), ExternalChatID: strconv.FormatInt(update.Message.Chat.ID, 10), ExternalThreadID: threadID, ConversationMode: mode}, Text: update.Message.Text}
	if update.Message.ReplyTo != nil {
		message.ReplyToExternalMessageID = strconv.FormatInt(update.Message.ReplyTo.MessageID, 10)
	}
	result, err := h.Service.Ingest(request.Context(), message)
	if err != nil {
		http.Error(w, "ingest failed", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}

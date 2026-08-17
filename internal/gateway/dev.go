package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
)

// DevDelivery is a token-free substitute for a provider delivery. It is
// intentionally process-local and is only enabled by POS_DEV_GATEWAY_ENABLED.
type DevDelivery struct {
	ID              string    `json:"id"`
	ProviderAccount string    `json:"provider_account_id"`
	ChatID          string    `json:"chat_id"`
	Text            string    `json:"text"`
	ArtifactIDs     []string  `json:"artifact_ids,omitempty"`
	IdempotencyKey  string    `json:"idempotency_key"`
	CreatedAt       time.Time `json:"created_at"`
}

// DevTransport records outbound messages so a complete Gateway workflow can
// be exercised without Telegram credentials.
type DevTransport struct {
	mu         sync.RWMutex
	deliveries []DevDelivery
	byKey      map[string]string
}

func NewDevTransport() *DevTransport { return &DevTransport{byKey: make(map[string]string)} }

func (t *DevTransport) Send(_ context.Context, identity Identity, text string, artifactIDs []string, idempotencyKey string) (string, error) {
	if identity.ProviderAccountID == "" || identity.ExternalChatID == "" || strings.TrimSpace(text) == "" || idempotencyKey == "" {
		return "", errors.New("invalid dev delivery")
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if existing := t.byKey[idempotencyKey]; existing != "" {
		return existing, nil
	}
	id := "dev-" + time.Now().UTC().Format("20060102T150405.000000000")
	t.byKey[idempotencyKey] = id
	t.deliveries = append(t.deliveries, DevDelivery{ID: id, ProviderAccount: identity.ProviderAccountID, ChatID: identity.ExternalChatID, Text: text, ArtifactIDs: append([]string(nil), artifactIDs...), IdempotencyKey: idempotencyKey, CreatedAt: time.Now().UTC()})
	return id, nil
}

func (t *DevTransport) Deliveries() []DevDelivery {
	t.mu.RLock()
	defer t.mu.RUnlock()
	result := make([]DevDelivery, len(t.deliveries))
	copy(result, t.deliveries)
	return result
}

// DevHandler exposes a deliberately small test surface. It is never mounted
// unless POS_DEV_GATEWAY_ENABLED=true.
type DevHandler struct {
	Service   *Service
	Transport *DevTransport
}

func (h DevHandler) Ingest(w http.ResponseWriter, request *http.Request) {
	if h.Service == nil {
		http.Error(w, "gateway unavailable", http.StatusServiceUnavailable)
		return
	}
	accountID := request.PathValue("bot_id")
	var input struct {
		MessageID string `json:"message_id"`
		UserID    string `json:"user_id"`
		ChatID    string `json:"chat_id"`
		ThreadID  string `json:"thread_id"`
		Mode      string `json:"mode"`
		Text      string `json:"text"`
	}
	if err := json.NewDecoder(request.Body).Decode(&input); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}
	if input.MessageID == "" {
		input.MessageID = time.Now().UTC().Format("20060102T150405.000000000")
	}
	if input.UserID == "" {
		input.UserID = "dev-user"
	}
	if input.ChatID == "" {
		input.ChatID = "dev-chat"
	}
	if input.Mode == "" {
		input.Mode = "private"
	}
	result, err := h.Service.Ingest(request.Context(), InboundMessage{ExternalMessageID: input.MessageID, Identity: Identity{Provider: "dev", ProviderAccountID: accountID, ExternalUserID: input.UserID, ExternalChatID: input.ChatID, ExternalThreadID: input.ThreadID, ConversationMode: input.Mode}, Text: input.Text})
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}

func (h DevHandler) Outbox(w http.ResponseWriter, _ *http.Request) {
	if h.Transport == nil {
		http.Error(w, "dev transport unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"deliveries": h.Transport.Deliveries()})
}

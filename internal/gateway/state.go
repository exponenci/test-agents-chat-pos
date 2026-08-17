package gateway

import (
	"context"
	"errors"
	"sync"
)

var ErrDeliveryBusy = errors.New("delivery is being processed")

// StateStore makes provider idempotency survive restarts. Begin operations
// atomically elect one caller as owner; the others receive the stored result
// or ErrDeliveryBusy while the owner is still working.
type StateStore interface {
	BeginInbound(context.Context, InboundMessage) (IngestResult, bool, error)
	CompleteInbound(context.Context, InboundMessage, IngestResult, error) error
	BeginOutbound(context.Context, Identity, string, []string, string) (string, bool, error)
	CompleteOutbound(context.Context, Identity, string, string, error) error
}

type ConversationState interface {
	RecordInbound(context.Context, string, string, InboundMessage) error
	RecordOutbound(context.Context, Identity, string) error
}

type memoryState struct {
	mu       sync.Mutex
	inbound  map[string]IngestResult
	inflight map[string]bool
	outbound map[string]string
}

func newMemoryState() *memoryState {
	return &memoryState{inbound: map[string]IngestResult{}, inflight: map[string]bool{}, outbound: map[string]string{}}
}

func (s *memoryState) BeginInbound(_ context.Context, message InboundMessage) (IngestResult, bool, error) {
	key := inboundKey(message)
	s.mu.Lock()
	defer s.mu.Unlock()
	if result, ok := s.inbound[key]; ok {
		result.Duplicate = true
		return result, true, nil
	}
	if s.inflight[key] {
		return IngestResult{}, false, ErrDeliveryBusy
	}
	s.inflight[key] = true
	return IngestResult{}, false, nil
}

func (s *memoryState) CompleteInbound(_ context.Context, message InboundMessage, result IngestResult, err error) error {
	key := inboundKey(message)
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.inflight, key)
	if err == nil {
		s.inbound[key] = result
	}
	return nil
}

func (s *memoryState) BeginOutbound(_ context.Context, identity Identity, _ string, _ []string, key string) (string, bool, error) {
	key = outboundKey(identity, key)
	s.mu.Lock()
	defer s.mu.Unlock()
	if deliveryID := s.outbound[key]; deliveryID != "" {
		return deliveryID, true, nil
	}
	if s.inflight[key] {
		return "", false, ErrDeliveryBusy
	}
	s.inflight[key] = true
	return "", false, nil
}

func (s *memoryState) CompleteOutbound(_ context.Context, identity Identity, key, deliveryID string, err error) error {
	key = outboundKey(identity, key)
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.inflight, key)
	if err == nil {
		s.outbound[key] = deliveryID
	}
	return nil
}

func inboundKey(message InboundMessage) string {
	return routeKey(message.Identity.Provider, message.Identity.ProviderAccountID) + ":" + message.ExternalMessageID
}

func outboundKey(identity Identity, key string) string {
	return routeKey(identity.Provider, identity.ProviderAccountID) + ":" + key
}

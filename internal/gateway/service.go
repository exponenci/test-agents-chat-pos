package gateway

import (
	"context"
	"errors"
	"sync"
)

type Identity struct{ Provider, ExternalUserID, ExternalChatID string }
type InboundMessage struct {
	ExternalMessageID        string
	Identity                 Identity
	Text                     string
	AttachmentRefs           []string
	ReplyToExternalMessageID string
}
type IngestResult struct {
	DeliveryID, RunID string
	Duplicate         bool
}
type Resolver interface {
	Resolve(context.Context, Identity) (workspaceID, userID string, err error)
}
type RunStarter interface {
	Start(ctx context.Context, workspaceID, userID, goal, idempotencyKey string) (runID string, duplicate bool, err error)
}
type Transport interface {
	Send(context.Context, Identity, string, []string, string) (deliveryID string, err error)
}
type Service struct {
	mu         sync.Mutex
	seen       map[string]IngestResult
	resolver   Resolver
	runs       RunStarter
	transports map[string]Transport
}

func New(resolver Resolver, runs RunStarter) *Service {
	return &Service{seen: make(map[string]IngestResult), resolver: resolver, runs: runs, transports: make(map[string]Transport)}
}
func (s *Service) RegisterTransport(provider string, transport Transport) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.transports[provider] = transport
}
func (s *Service) Ingest(ctx context.Context, message InboundMessage) (IngestResult, error) {
	if message.ExternalMessageID == "" || message.Identity.Provider == "" || message.Text == "" {
		return IngestResult{}, errors.New("invalid inbound message")
	}
	key := message.Identity.Provider + ":" + message.ExternalMessageID
	s.mu.Lock()
	if result, ok := s.seen[key]; ok {
		result.Duplicate = true
		s.mu.Unlock()
		return result, nil
	}
	s.mu.Unlock()
	workspaceID, userID, err := s.resolver.Resolve(ctx, message.Identity)
	if err != nil {
		return IngestResult{}, err
	}
	runID, duplicate, err := s.runs.Start(ctx, workspaceID, userID, message.Text, "inbound:"+key)
	if err != nil {
		return IngestResult{}, err
	}
	result := IngestResult{DeliveryID: key, RunID: runID, Duplicate: duplicate}
	s.mu.Lock()
	s.seen[key] = result
	s.mu.Unlock()
	return result, nil
}
func (s *Service) Send(ctx context.Context, identity Identity, text string, artifactIDs []string, idempotencyKey string) (string, error) {
	s.mu.Lock()
	transport := s.transports[identity.Provider]
	s.mu.Unlock()
	if transport == nil {
		return "", errors.New("transport not registered")
	}
	return transport.Send(ctx, identity, text, artifactIDs, idempotencyKey)
}

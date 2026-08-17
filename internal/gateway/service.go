package gateway

import (
	"context"
	"errors"
	"strings"
	"sync"
)

type Identity struct {
	Provider          string
	ProviderAccountID string
	ExternalUserID    string
	ExternalChatID    string
	ExternalThreadID  string
	ConversationMode  string
}
type InboundMessage struct {
	ExternalMessageID        string
	Identity                 Identity
	Text                     string
	AttachmentRefs           []string
	ReplyToExternalMessageID string
}
type IngestResult struct {
	DeliveryID        string
	RunID             string
	ActorID           string
	ProviderAccountID string
	Duplicate         bool
}
type Resolver interface {
	Resolve(context.Context, Identity, string) (workspaceID, userID string, err error)
}
type RunStarter interface {
	Start(ctx context.Context, workspaceID, userID, actorID, goal, idempotencyKey string, identity Identity) (runID string, duplicate bool, err error)
	Approve(ctx context.Context, workspaceID, runID, stepID, token string) error
}
type Transport interface {
	Send(context.Context, Identity, string, []string, string) (deliveryID string, err error)
}
type Service struct {
	mu       sync.Mutex
	resolver Resolver
	runs     RunStarter
	routes   map[string]Route
	state    StateStore
	audit    func(context.Context, AuditEvent)
}

type AuditEvent struct {
	WorkspaceID, PrincipalID, Action, ResourceID, Outcome string
	Details                                               map[string]any
}

// Route binds a user-visible provider account to the durable actor identity it
// represents. Actor selection comes from this trusted configuration, never
// from an inbound message body.
type Route struct {
	ActorID   string
	Transport Transport
}

func New(resolver Resolver, runs RunStarter) *Service {
	return NewWithState(resolver, runs, newMemoryState())
}

func NewWithState(resolver Resolver, runs RunStarter, state StateStore) *Service {
	if state == nil {
		state = newMemoryState()
	}
	return &Service{resolver: resolver, runs: runs, routes: make(map[string]Route), state: state}
}

func (s *Service) SetAuditor(auditor func(context.Context, AuditEvent)) { s.audit = auditor }

func (s *Service) RegisterRoute(provider, providerAccountID, actorID string, transport Transport) error {
	if provider == "" || providerAccountID == "" || actorID == "" || transport == nil {
		return errors.New("provider, provider account, actor and transport are required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := routeKey(provider, providerAccountID)
	if _, exists := s.routes[key]; exists {
		return errors.New("route already registered")
	}
	s.routes[key] = Route{ActorID: actorID, Transport: transport}
	return nil
}
func (s *Service) Ingest(ctx context.Context, message InboundMessage) (result IngestResult, err error) {
	if message.ExternalMessageID == "" || message.Identity.Provider == "" || message.Identity.ProviderAccountID == "" || message.Text == "" {
		return IngestResult{}, errors.New("invalid inbound message")
	}
	routeID := routeKey(message.Identity.Provider, message.Identity.ProviderAccountID)
	s.mu.Lock()
	route, registered := s.routes[routeID]
	if !registered {
		s.mu.Unlock()
		return IngestResult{}, errors.New("provider account route not registered")
	}
	s.mu.Unlock()
	stored, duplicate, err := s.state.BeginInbound(ctx, message)
	if err != nil || duplicate {
		return stored, err
	}
	defer func() { _ = s.state.CompleteInbound(context.WithoutCancel(ctx), message, result, err) }()
	workspaceID, userID, err := s.resolver.Resolve(ctx, message.Identity, route.ActorID)
	if err != nil {
		return IngestResult{}, err
	}
	if conversations, ok := s.state.(ConversationState); ok {
		if err = conversations.RecordInbound(ctx, workspaceID, route.ActorID, message); err != nil {
			return IngestResult{}, err
		}
	}
	defer func() {
		if s.audit == nil {
			return
		}
		outcome := "succeeded"
		if err != nil {
			outcome = "failed"
		}
		s.audit(context.WithoutCancel(ctx), AuditEvent{WorkspaceID: workspaceID, PrincipalID: message.Identity.Provider + ":" + message.Identity.ExternalUserID, Action: "gateway.ingest", ResourceID: result.RunID, Outcome: outcome, Details: map[string]any{"provider_account_id": message.Identity.ProviderAccountID, "actor_id": route.ActorID}})
	}()
	fields := strings.Fields(message.Text)
	if len(fields) == 4 && fields[0] == "/approve" {
		if approveErr := s.runs.Approve(ctx, workspaceID, fields[1], fields[2], fields[3]); approveErr != nil {
			err = approveErr
			return IngestResult{}, err
		}
		result = IngestResult{DeliveryID: inboundKey(message), RunID: fields[1], ActorID: route.ActorID, ProviderAccountID: message.Identity.ProviderAccountID}
		return result, nil
	}
	runID, duplicate, err := s.runs.Start(ctx, workspaceID, userID, route.ActorID, message.Text, "inbound:"+inboundKey(message), message.Identity)
	if err != nil {
		return IngestResult{}, err
	}
	result = IngestResult{DeliveryID: inboundKey(message), RunID: runID, ActorID: route.ActorID, ProviderAccountID: message.Identity.ProviderAccountID, Duplicate: duplicate}
	return result, nil
}
func (s *Service) Send(ctx context.Context, identity Identity, text string, artifactIDs []string, idempotencyKey string) (string, error) {
	s.mu.Lock()
	route := s.routes[routeKey(identity.Provider, identity.ProviderAccountID)]
	s.mu.Unlock()
	if route.Transport == nil {
		return "", errors.New("provider account route not registered")
	}
	deliveryID, duplicate, err := s.state.BeginOutbound(ctx, identity, text, artifactIDs, idempotencyKey)
	if err != nil || duplicate {
		return deliveryID, err
	}
	deliveryID, err = route.Transport.Send(ctx, identity, text, artifactIDs, idempotencyKey)
	completeErr := s.state.CompleteOutbound(context.WithoutCancel(ctx), identity, idempotencyKey, deliveryID, err)
	if err == nil && completeErr != nil {
		return "", completeErr
	}
	if err == nil {
		if conversations, ok := s.state.(ConversationState); ok {
			if recordErr := conversations.RecordOutbound(context.WithoutCancel(ctx), identity, text); recordErr != nil {
				return deliveryID, recordErr
			}
		}
	}
	return deliveryID, err
}

func routeKey(provider, providerAccountID string) string {
	return provider + ":" + providerAccountID
}

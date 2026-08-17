package eventstore

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/sigaziev/agents-chat-pos/internal/id"
	"github.com/sigaziev/agents-chat-pos/internal/platform"
)

var ErrWrongExpectedVersion = errors.New("wrong expected aggregate version")

type Draft struct {
	Type, ProducedByType, ProducedByID, CorrelationID, CausationID, IdempotencyKey string
	SchemaVersion                                                                  uint32
	OccurredAt                                                                     time.Time
	Payload                                                                        []byte
	Attributes                                                                     map[string]string
}

type Store struct {
	mu          sync.Mutex
	events      []platform.Event
	streams     map[string][]int
	idempotency map[string]int
	outbox      []platform.OutboxMessage
}

func New() *Store { return &Store{streams: make(map[string][]int), idempotency: make(map[string]int)} }

// Append atomically records canonical events and their outbox messages.
func (s *Store) Append(workspaceID, aggregateType, aggregateID string, expectedVersion uint64, drafts []Draft) ([]platform.Event, error) {
	if workspaceID == "" || aggregateType == "" || aggregateID == "" || len(drafts) == 0 {
		return nil, errors.New("invalid append")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	streamKey := workspaceID + ":" + aggregateType + ":" + aggregateID
	current := uint64(len(s.streams[streamKey]))
	if current != expectedVersion {
		return nil, ErrWrongExpectedVersion
	}
	for _, draft := range drafts {
		if draft.IdempotencyKey != "" {
			if _, exists := s.idempotency[workspaceID+":"+draft.IdempotencyKey]; exists {
				return nil, errors.New("duplicate event idempotency key")
			}
		}
	}
	result := make([]platform.Event, 0, len(drafts))
	now := time.Now().UTC()
	for i, draft := range drafts {
		occurred := draft.OccurredAt
		if occurred.IsZero() {
			occurred = now
		}
		event := platform.Event{
			ID: id.New(), WorkspaceID: workspaceID, AggregateType: aggregateType, AggregateID: aggregateID,
			AggregateVersion: current + uint64(i) + 1, Type: draft.Type, SchemaVersion: draft.SchemaVersion,
			OccurredAt: occurred, RecordedAt: now, ProducedByType: draft.ProducedByType,
			ProducedByID: draft.ProducedByID, CorrelationID: draft.CorrelationID, CausationID: draft.CausationID,
			IdempotencyKey: draft.IdempotencyKey, Payload: append([]byte(nil), draft.Payload...), Attributes: draft.Attributes,
		}
		index := len(s.events)
		s.events = append(s.events, event)
		s.streams[streamKey] = append(s.streams[streamKey], index)
		if event.IdempotencyKey != "" {
			s.idempotency[workspaceID+":"+event.IdempotencyKey] = index
		}
		subject := fmt.Sprintf("pos.event.workspace.%s.%s", workspaceID, event.Type)
		s.outbox = append(s.outbox, platform.OutboxMessage{ID: id.New(), EventID: event.ID, Subject: subject, Payload: append([]byte(nil), event.Payload...), CreatedAt: now})
		result = append(result, event)
	}
	return result, nil
}

func (s *Store) ReadStream(workspaceID, aggregateType, aggregateID string, afterVersion uint64) []platform.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	var result []platform.Event
	for _, index := range s.streams[workspaceID+":"+aggregateType+":"+aggregateID] {
		event := s.events[index]
		if event.AggregateVersion > afterVersion {
			result = append(result, event)
		}
	}
	return result
}
func (s *Store) ReadByCorrelation(workspaceID, correlationID string) []platform.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	var result []platform.Event
	for _, event := range s.events {
		if event.WorkspaceID == workspaceID && event.CorrelationID == correlationID {
			result = append(result, event)
		}
	}
	return result
}
func (s *Store) ClaimOutbox(limit int) []platform.OutboxMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit <= 0 {
		limit = 100
	}
	var result []platform.OutboxMessage
	for _, message := range s.outbox {
		if message.PublishedAt.IsZero() {
			result = append(result, message)
			if len(result) == limit {
				break
			}
		}
	}
	return result
}
func (s *Store) MarkPublished(messageID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.outbox {
		if s.outbox[i].ID == messageID {
			s.outbox[i].PublishedAt = time.Now().UTC()
			return
		}
	}
}
func (s *Store) MarkPublishFailed(messageID, message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.outbox {
		if s.outbox[i].ID == messageID {
			s.outbox[i].Attempts++
			s.outbox[i].LastError = message
			return
		}
	}
}

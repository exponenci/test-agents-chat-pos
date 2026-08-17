package item

import (
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/sigaziev/agents-chat-pos/internal/id"
)

type Status uint8

const (
	Active Status = iota + 1
	Completed
	Archived
	Deleted
)

type Item struct {
	ID, WorkspaceID, Kind, Title, BodyType string
	Version                                uint64
	Status                                 Status
	Body                                   []byte
	TagIDs                                 []string
	EffectiveAt, CreatedAt, UpdatedAt      time.Time
}
type Store struct {
	mu        sync.RWMutex
	items     map[string]Item
	byKey     map[string]string
	bodyTypes map[string]string
}

func NewStore(registeredBodyTypes map[string]string) *Store {
	return &Store{items: make(map[string]Item), byKey: make(map[string]string), bodyTypes: registeredBodyTypes}
}
func (s *Store) Create(record Item, idempotencyKey string) (Item, bool, error) {
	if record.WorkspaceID == "" || record.Kind == "" || idempotencyKey == "" {
		return Item{}, false, errors.New("invalid item")
	}
	expected, ok := s.bodyTypes[record.Kind]
	if !ok || expected != record.BodyType {
		return Item{}, false, errors.New("kind and body type do not match")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := record.WorkspaceID + ":" + idempotencyKey
	if existing, ok := s.byKey[key]; ok {
		return s.items[existing], true, nil
	}
	if record.ID == "" {
		record.ID = id.New()
	}
	now := time.Now().UTC()
	record.Version = 1
	record.CreatedAt, record.UpdatedAt = now, now
	if record.Status == 0 {
		record.Status = Active
	}
	s.items[record.ID] = clone(record)
	s.byKey[key] = record.ID
	return clone(record), false, nil
}
func (s *Store) Update(replacement Item, expectedVersion uint64) (Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.items[replacement.ID]
	if !ok || current.WorkspaceID != replacement.WorkspaceID {
		return Item{}, errors.New("item not found")
	}
	if current.Version != expectedVersion {
		return Item{}, errors.New("optimistic concurrency conflict")
	}
	expected, ok := s.bodyTypes[replacement.Kind]
	if !ok || expected != replacement.BodyType {
		return Item{}, errors.New("kind and body type do not match")
	}
	replacement.Version = current.Version + 1
	replacement.CreatedAt = current.CreatedAt
	replacement.UpdatedAt = time.Now().UTC()
	s.items[replacement.ID] = clone(replacement)
	return clone(replacement), nil
}
func (s *Store) Get(workspaceID, itemID string) (Item, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	record, ok := s.items[itemID]
	if !ok || record.WorkspaceID != workspaceID {
		return Item{}, errors.New("item not found")
	}
	return clone(record), nil
}
func (s *Store) Timeline(workspaceID string, limit int) []Item {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var result []Item
	for _, record := range s.items {
		if record.WorkspaceID == workspaceID && record.Status != Deleted {
			result = append(result, clone(record))
		}
	}
	sort.Slice(result, func(i, j int) bool {
		left, right := result[i].EffectiveAt, result[j].EffectiveAt
		if left.IsZero() {
			left = result[i].CreatedAt
		}
		if right.IsZero() {
			right = result[j].CreatedAt
		}
		return left.After(right)
	})
	if limit > 0 && len(result) > limit {
		result = result[:limit]
	}
	return result
}
func clone(record Item) Item {
	record.Body = append([]byte(nil), record.Body...)
	record.TagIDs = append([]string(nil), record.TagIDs...)
	return record
}

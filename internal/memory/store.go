package memory

import (
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sigaziev/agents-chat-pos/internal/id"
)

type Kind uint8

const (
	CoreProfile Kind = iota + 1
	Semantic
	Episodic
	Procedural
)

type Provenance struct {
	SourceType string
	SourceID   string
}
type Record struct {
	ID, WorkspaceID, Subject, Content      string
	Kind                                   Kind
	Confidence                             float32
	ValidFrom, ValidUntil, LastConfirmedAt time.Time
	Provenance                             []Provenance
	Attributes                             map[string]string
	CreatedAt, UpdatedAt                   time.Time
}
type scored struct {
	record Record
	score  float64
}
type Store struct {
	mu      sync.RWMutex
	records map[string]Record
}

func NewStore() *Store { return &Store{records: make(map[string]Record)} }
func (s *Store) Put(record Record) (Record, error) {
	if record.WorkspaceID == "" || record.Subject == "" || record.Content == "" || len(record.Provenance) == 0 {
		return Record{}, errors.New("memory requires workspace, content and provenance")
	}
	if record.ID == "" {
		record.ID = id.New()
	}
	if record.Confidence < 0 || record.Confidence > 1 {
		return Record{}, errors.New("confidence out of range")
	}
	now := time.Now().UTC()
	if record.CreatedAt.IsZero() {
		record.CreatedAt = now
	}
	record.UpdatedAt = now
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records[record.ID] = record
	return record, nil
}
func (s *Store) Core(workspaceID string) []Record {
	return s.Search(workspaceID, "", []Kind{CoreProfile}, 100, time.Now())
}
func (s *Store) Search(workspaceID, query string, kinds []Kind, limit int, relevantAt time.Time) []Record {
	if limit <= 0 {
		limit = 10
	}
	allowed := make(map[Kind]bool)
	for _, kind := range kinds {
		allowed[kind] = true
	}
	terms := strings.Fields(strings.ToLower(query))
	s.mu.RLock()
	defer s.mu.RUnlock()
	var candidates []scored
	for _, record := range s.records {
		if record.WorkspaceID != workspaceID || (len(allowed) > 0 && !allowed[record.Kind]) || (!record.ValidFrom.IsZero() && relevantAt.Before(record.ValidFrom)) || (!record.ValidUntil.IsZero() && !relevantAt.Before(record.ValidUntil)) {
			continue
		}
		haystack := strings.ToLower(record.Subject + " " + record.Content)
		score := float64(record.Confidence)
		for _, term := range terms {
			if strings.Contains(haystack, term) {
				score += 1
			}
		}
		if len(terms) == 0 || score > float64(record.Confidence) {
			candidates = append(candidates, scored{record, score})
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].score == candidates[j].score {
			return candidates[i].record.UpdatedAt.After(candidates[j].record.UpdatedAt)
		}
		return candidates[i].score > candidates[j].score
	})
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	result := make([]Record, len(candidates))
	for i := range candidates {
		result[i] = candidates[i].record
	}
	return result
}
func (s *Store) Forget(workspaceID string, ids ...string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	for _, memoryID := range ids {
		if record, ok := s.records[memoryID]; ok && record.WorkspaceID == workspaceID {
			delete(s.records, memoryID)
			count++
		}
	}
	return count
}

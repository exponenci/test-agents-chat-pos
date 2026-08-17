package artifact

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sync"
	"time"

	"github.com/sigaziev/agents-chat-pos/internal/id"
)

type Artifact struct {
	ID               string
	WorkspaceID      string
	RunID            string
	StepID           string
	Kind             string
	MediaType        string
	StorageURI       string
	SHA256           string
	SizeBytes        uint64
	CreatedByActorID string
	Metadata         map[string]string
	CreatedAt        time.Time
}

type Store interface {
	Put(workspaceID, runID, stepID, actorID, kind, mediaType string, content []byte) (Artifact, error)
	Get(workspaceID, artifactID string) (Artifact, []byte, error)
}

type MemoryStore struct {
	mu      sync.RWMutex
	objects map[string][]byte
	meta    map[string]Artifact
	byHash  map[string]string
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{objects: make(map[string][]byte), meta: make(map[string]Artifact), byHash: make(map[string]string)}
}

func (s *MemoryStore) Put(workspaceID, runID, stepID, actorID, kind, mediaType string, content []byte) (Artifact, error) {
	if workspaceID == "" || kind == "" || mediaType == "" {
		return Artifact{}, errors.New("invalid artifact metadata")
	}
	digest := sha256.Sum256(content)
	hash := hex.EncodeToString(digest[:])
	s.mu.Lock()
	defer s.mu.Unlock()
	if existingID, ok := s.byHash[workspaceID+":"+hash]; ok {
		return s.meta[existingID], nil
	}
	artifact := Artifact{
		ID: id.New(), WorkspaceID: workspaceID, RunID: runID, StepID: stepID, Kind: kind,
		MediaType: mediaType, StorageURI: "memory://sha256/" + hash, SHA256: hash,
		SizeBytes: uint64(len(content)), CreatedByActorID: actorID, CreatedAt: time.Now().UTC(),
	}
	s.objects[hash] = append([]byte(nil), content...)
	s.meta[artifact.ID] = artifact
	s.byHash[workspaceID+":"+hash] = artifact.ID
	return artifact, nil
}

func (s *MemoryStore) Get(workspaceID, artifactID string) (Artifact, []byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	artifact, ok := s.meta[artifactID]
	if !ok || artifact.WorkspaceID != workspaceID {
		return Artifact{}, nil, errors.New("artifact not found")
	}
	return artifact, append([]byte(nil), s.objects[artifact.SHA256]...), nil
}

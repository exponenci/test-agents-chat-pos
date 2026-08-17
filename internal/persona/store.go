package persona

import (
	"errors"
	"sort"
	"strconv"
	"sync"
)

type Spec struct {
	ID               string
	Version          uint32
	Name             string
	Role             string
	Instructions     string
	Tone             string
	CapabilityIDs    []string
	ModelConfig      map[string]any
	MemoryPolicy     map[string]any
	RiskPolicy       map[string]any
	Metadata         map[string]any
	MaxParallel      uint32
	SerializeByActor bool
}

type Actor struct {
	WorkspaceID string
	ActorID     string
	Spec        Spec
	Enabled     bool
}

type Store interface {
	PutSpec(Spec) error
	BindActor(workspaceID, actorID, specID string, version uint32) error
	GetActor(workspaceID, actorID string) (Actor, error)
	ListActors(workspaceID string) ([]Actor, error)
}

type MemoryStore struct {
	mu     sync.RWMutex
	specs  map[string]Spec
	actors map[string]Actor
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{specs: make(map[string]Spec), actors: make(map[string]Actor)}
}

func (s *MemoryStore) PutSpec(spec Spec) error {
	if spec.ID == "" || spec.Version == 0 || spec.Name == "" || spec.Role == "" || spec.Instructions == "" {
		return errors.New("persona ID, version, name, role and instructions are required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.specs[specKey(spec.ID, spec.Version)] = cloneSpec(spec)
	return nil
}

func (s *MemoryStore) BindActor(workspaceID, actorID, specID string, version uint32) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	spec, ok := s.specs[specKey(specID, version)]
	if workspaceID == "" || actorID == "" || !ok {
		return errors.New("workspace, actor and existing persona spec are required")
	}
	s.actors[workspaceID+":"+actorID] = Actor{WorkspaceID: workspaceID, ActorID: actorID, Spec: cloneSpec(spec), Enabled: true}
	return nil
}

func (s *MemoryStore) GetActor(workspaceID, actorID string) (Actor, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	actor, ok := s.actors[workspaceID+":"+actorID]
	if !ok {
		return Actor{}, errors.New("persona actor not found")
	}
	actor.Spec = cloneSpec(actor.Spec)
	return actor, nil
}

func (s *MemoryStore) ListActors(workspaceID string) ([]Actor, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var result []Actor
	for _, actor := range s.actors {
		if actor.WorkspaceID == workspaceID {
			actor.Spec = cloneSpec(actor.Spec)
			result = append(result, actor)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ActorID < result[j].ActorID })
	return result, nil
}

func DefaultTeam() map[string]Spec {
	return map[string]Spec{
		"generalist":      {ID: "00000000000000000000000000000101", Version: 1, Name: "Chief Assistant", Role: "coordinator", Instructions: "Understand the goal, delegate specialist work, preserve disagreements, and synthesize an actionable answer.", Tone: "clear and composed", MaxParallel: 1, SerializeByActor: true},
		"finance-advisor": {ID: "00000000000000000000000000000102", Version: 1, Name: "Finance Advisor", Role: "finance", Instructions: "Analyze budgets, trade-offs, uncertainty, and financial risk. Never present regulated advice as certainty.", Tone: "precise and cautious", MaxParallel: 1, SerializeByActor: true},
		"routine-coach":   {ID: "00000000000000000000000000000103", Version: 1, Name: "Routine Coach", Role: "routines", Instructions: "Turn intentions into realistic routines, track missing reasons, and avoid shame-based follow-ups.", Tone: "warm and practical", MaxParallel: 1, SerializeByActor: true},
		"therapist":       {ID: "00000000000000000000000000000104", Version: 1, Name: "Wellbeing Companion", Role: "wellbeing", Instructions: "Support reflection without claiming diagnosis or replacing licensed care; escalate imminent safety risks.", Tone: "empathetic and bounded", MaxParallel: 1, SerializeByActor: true},
		"developer":       {ID: "00000000000000000000000000000105", Version: 1, Name: "Builder", Role: "engineering", Instructions: "Design, implement, test, and explain technical work while preserving system invariants.", Tone: "direct and evidence-driven", MaxParallel: 1, SerializeByActor: true},
	}
}

func specKey(id string, version uint32) string {
	return id + ":" + strconv.FormatUint(uint64(version), 10)
}

func cloneSpec(spec Spec) Spec {
	result := spec
	result.CapabilityIDs = append([]string(nil), spec.CapabilityIDs...)
	result.ModelConfig = cloneMap(spec.ModelConfig)
	result.MemoryPolicy = cloneMap(spec.MemoryPolicy)
	result.RiskPolicy = cloneMap(spec.RiskPolicy)
	result.Metadata = cloneMap(spec.Metadata)
	return result
}

func cloneMap(values map[string]any) map[string]any {
	result := make(map[string]any, len(values))
	for key, value := range values {
		result[key] = value
	}
	return result
}

package workflow

import (
	"errors"
	"sync"
)

var (
	ErrRunNotFound = errors.New("run not found")
	ErrConflict    = errors.New("optimistic concurrency conflict")
)

type Repository interface {
	Create(run *Run) (*Run, bool, error)
	Get(workspaceID, runID string) (*Run, error)
	Update(run *Run, expectedVersion uint64) error
	ListActive() ([]*Run, error)
	List(workspaceID string) ([]*Run, error)
}

type MemoryRepository struct {
	mu          sync.RWMutex
	runs        map[string]*Run
	idempotency map[string]string
}

func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{runs: make(map[string]*Run), idempotency: make(map[string]string)}
}

func (r *MemoryRepository) Create(run *Run) (*Run, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := run.WorkspaceID + ":" + run.IdempotencyKey
	if id, ok := r.idempotency[key]; ok {
		return cloneRun(r.runs[id]), true, nil
	}
	r.runs[run.ID] = cloneRun(run)
	r.idempotency[key] = run.ID
	return cloneRun(run), false, nil
}

func (r *MemoryRepository) Get(workspaceID, runID string) (*Run, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	run, ok := r.runs[runID]
	if !ok || run.WorkspaceID != workspaceID {
		return nil, ErrRunNotFound
	}
	return cloneRun(run), nil
}

func (r *MemoryRepository) Update(run *Run, expectedVersion uint64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	current, ok := r.runs[run.ID]
	if !ok {
		return ErrRunNotFound
	}
	if current.Version != expectedVersion {
		return ErrConflict
	}
	r.runs[run.ID] = cloneRun(run)
	return nil
}

func (r *MemoryRepository) ListActive() ([]*Run, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var result []*Run
	for _, run := range r.runs {
		if run.Status != RunSucceeded && run.Status != RunFailed && run.Status != RunCanceled {
			result = append(result, cloneRun(run))
		}
	}
	return result, nil
}

func (r *MemoryRepository) List(workspaceID string) ([]*Run, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var result []*Run
	for _, run := range r.runs {
		if run.WorkspaceID == workspaceID {
			result = append(result, cloneRun(run))
		}
	}
	return result, nil
}

func cloneRun(run *Run) *Run {
	copyRun := *run
	copyRun.Conversation = run.Conversation
	copyRun.Steps = make(map[string]*Step, len(run.Steps))
	copyRun.Metadata = make(map[string]string, len(run.Metadata))
	for key, value := range run.Metadata {
		copyRun.Metadata[key] = value
	}
	for id, step := range run.Steps {
		copyStep := *step
		copyStep.DependencyIDs = append([]string(nil), step.DependencyIDs...)
		copyStep.Input = append([]byte(nil), step.Input...)
		copyStep.InputArtifactIDs = append([]string(nil), step.InputArtifactIDs...)
		copyStep.OutputArtifactIDs = append([]string(nil), step.OutputArtifactIDs...)
		copyStep.Attempts = make([]*StepAttempt, len(step.Attempts))
		for i, attempt := range step.Attempts {
			copyAttempt := *attempt
			copyStep.Attempts[i] = &copyAttempt
		}
		copyRun.Steps[id] = &copyStep
	}
	return &copyRun
}

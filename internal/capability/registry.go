package capability

import (
	"errors"
	"sort"
	"sync"
)

type Status uint8

const (
	StatusAvailable Status = iota + 1
	StatusDegraded
	StatusDisabled
)

type Capability struct {
	ID                  string
	Version             string
	Name                string
	Status              Status
	ServerID            string
	ToolNames           []string
	RequiredPermissions []string
	RiskLevel           uint8
	SchemaDigest        string
	Source              string
}

var ErrUnavailable = errors.New("capability unavailable")

type Registry struct {
	mu      sync.RWMutex
	entries map[string]Capability
}

func NewRegistry() *Registry { return &Registry{entries: make(map[string]Capability)} }

func (r *Registry) Put(c Capability) error {
	if c.ID == "" || c.Version == "" || c.RiskLevel > 4 {
		return errors.New("invalid capability")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.entries[c.ID] = c
	return nil
}

func (r *Registry) Get(id string) (Capability, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	c, ok := r.entries[id]
	return c, ok && c.Status == StatusAvailable
}

func (r *Registry) IDs() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	ids := make([]string, 0, len(r.entries))
	for id, c := range r.entries {
		if c.Status == StatusAvailable {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

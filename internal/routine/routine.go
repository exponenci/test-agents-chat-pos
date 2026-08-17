package routine

import (
	"errors"
	"time"
)

type State uint8

const (
	Unknown State = iota
	Done
	Skipped
)

type Entry struct {
	ID, Title         string
	RequireSkipReason bool
}
type Definition struct {
	ID, WorkspaceID, Name string
	Entries               []Entry
	MorningDelay          time.Duration
	EveningAt             string
}
type Observation struct {
	EntryID    string
	State      State
	Reason     string
	ObservedAt time.Time
}
type FollowUp struct{ EntryID, Question string }

func Validate(definition Definition) error {
	if definition.ID == "" || definition.WorkspaceID == "" || len(definition.Entries) == 0 {
		return errors.New("invalid routine definition")
	}
	seen := map[string]bool{}
	for _, entry := range definition.Entries {
		if entry.ID == "" || entry.Title == "" || seen[entry.ID] {
			return errors.New("routine entries require unique ids and titles")
		}
		seen[entry.ID] = true
	}
	return nil
}
func Reconcile(definition Definition, observations []Observation) []FollowUp {
	latest := make(map[string]Observation)
	for _, observation := range observations {
		if current, ok := latest[observation.EntryID]; !ok || observation.ObservedAt.After(current.ObservedAt) {
			latest[observation.EntryID] = observation
		}
	}
	var result []FollowUp
	for _, entry := range definition.Entries {
		observation, ok := latest[entry.ID]
		if !ok || observation.State == Unknown {
			result = append(result, FollowUp{EntryID: entry.ID, Question: "Удалось выполнить: " + entry.Title + "?"})
			continue
		}
		if observation.State == Skipped && entry.RequireSkipReason && observation.Reason == "" {
			result = append(result, FollowUp{EntryID: entry.ID, Question: "Почему не получилось выполнить: " + entry.Title + "?"})
		}
	}
	return result
}

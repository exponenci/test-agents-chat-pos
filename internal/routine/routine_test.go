package routine

import (
	"testing"
	"time"
)

func TestReconcile_AsksOnlyUnknownAndMissingReason(t *testing.T) {
	definition := Definition{ID: "morning", WorkspaceID: "w", Entries: []Entry{{ID: "meds", Title: "лекарства"}, {ID: "exercise", Title: "зарядку", RequireSkipReason: true}, {ID: "breakfast", Title: "завтрак"}}}
	now := time.Now()
	followups := Reconcile(definition, []Observation{{EntryID: "meds", State: Done, ObservedAt: now}, {EntryID: "exercise", State: Skipped, ObservedAt: now}})
	if len(followups) != 2 {
		t.Fatalf("got %d followups, want 2", len(followups))
	}
	if followups[0].EntryID != "exercise" || followups[1].EntryID != "breakfast" {
		t.Fatalf("unexpected followups: %#v", followups)
	}
}

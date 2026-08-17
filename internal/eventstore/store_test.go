package eventstore

import (
	"errors"
	"testing"
)

func TestStore_AppendIsVersionedAndCreatesOutbox(t *testing.T) {
	store := New()
	events, err := store.Append("workspace", "run", "run-1", 0, []Draft{{Type: "pos.workflow.run_started", SchemaVersion: 1, IdempotencyKey: "start-1"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].AggregateVersion != 1 {
		t.Fatalf("unexpected events: %#v", events)
	}
	if got := len(store.ClaimOutbox(10)); got != 1 {
		t.Fatalf("outbox count = %d, want 1", got)
	}
	_, err = store.Append("workspace", "run", "run-1", 0, []Draft{{Type: "invalid"}})
	if !errors.Is(err, ErrWrongExpectedVersion) {
		t.Fatalf("got %v, want version error", err)
	}
}

func TestStore_IdempotencyIsWorkspaceScoped(t *testing.T) {
	store := New()
	_, err := store.Append("one", "run", "same", 0, []Draft{{Type: "started", IdempotencyKey: "key"}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.Append("two", "run", "same", 0, []Draft{{Type: "started", IdempotencyKey: "key"}})
	if err != nil {
		t.Fatal(err)
	}
}

package policy

import (
	"testing"
	"time"
)

func TestApprovalStore_BindsTokenToExactAction(t *testing.T) {
	store := NewApprovalStore()
	_, token, err := store.Request("w", "r", "s", "actor", "broker.order.place", "hash", 4, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Consume(token, "actor", "broker.order.place", "changed", 4); err == nil {
		t.Fatal("expected changed arguments to invalidate approval")
	}
	if err := store.Consume(token, "actor", "broker.order.place", "hash", 4); err != nil {
		t.Fatal(err)
	}
	if err := store.Consume(token, "actor", "broker.order.place", "hash", 4); err == nil {
		t.Fatal("expected one-time token")
	}
}

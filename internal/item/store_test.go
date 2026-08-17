package item

import "testing"

func TestStore_ValidatesKindAndOptimisticVersion(t *testing.T) {
	store := NewStore(map[string]string{"task": "pos.item.v1.TaskBody"})
	created, duplicate, err := store.Create(Item{WorkspaceID: "w", Kind: "task", BodyType: "pos.item.v1.TaskBody", Title: "test"}, "one")
	if err != nil || duplicate {
		t.Fatalf("create: duplicate=%v err=%v", duplicate, err)
	}
	created.Title = "updated"
	if _, err := store.Update(created, 9); err == nil {
		t.Fatal("expected version conflict")
	}
	if _, _, err := store.Create(Item{WorkspaceID: "w", Kind: "task", BodyType: "wrong"}, "two"); err == nil {
		t.Fatal("expected body type rejection")
	}
}

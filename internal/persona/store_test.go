package persona

import "testing"

func TestMemoryStore_BindsVersionedPersonaToActor(t *testing.T) {
	store := NewMemoryStore()
	spec := DefaultTeam()["finance-advisor"]
	if err := store.PutSpec(spec); err != nil {
		t.Fatal(err)
	}
	if err := store.BindActor("workspace", "finance-advisor", spec.ID, spec.Version); err != nil {
		t.Fatal(err)
	}
	actor, err := store.GetActor("workspace", "finance-advisor")
	if err != nil {
		t.Fatal(err)
	}
	if actor.Spec.Role != "finance" || !actor.Enabled {
		t.Fatalf("actor=%#v", actor)
	}
}

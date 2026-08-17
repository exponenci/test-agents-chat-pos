package workflow

import "testing"

func TestValidatePlan_RejectsCycle(t *testing.T) {
	plan := Plan{Steps: []PlannedStep{
		{ID: "a", Name: "a", ActorID: "actor", DependencyIDs: []string{"b"}},
		{ID: "b", Name: "b", ActorID: "actor", DependencyIDs: []string{"a"}},
	}}
	if err := ValidatePlan(plan); err == nil {
		t.Fatal("expected cyclic plan to be rejected")
	}
}

func TestValidatePatch_ProtectsCompletedHistory(t *testing.T) {
	run := &Run{PlanVersion: 2, Steps: map[string]*Step{"done": {ID: "done", Name: "done", ActorID: "actor", Status: StepSucceeded}}}
	err := ValidatePatch(run, PlanPatch{BasedOnVersion: 2, CancelPendingStepIDs: []string{"done"}})
	if err == nil {
		t.Fatal("expected completed step mutation to be rejected")
	}
}

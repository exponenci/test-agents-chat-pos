package workflow

import (
	"errors"
	"fmt"
)

func ValidatePlan(plan Plan) error {
	if len(plan.Steps) == 0 {
		return errors.New("plan must contain at least one step")
	}
	steps := make(map[string]PlannedStep, len(plan.Steps))
	for _, step := range plan.Steps {
		if step.ID == "" || step.Name == "" || step.ActorID == "" {
			return errors.New("step id, name and actor are required")
		}
		if step.RiskLevel > 4 {
			return fmt.Errorf("step %s: invalid risk level", step.ID)
		}
		if _, exists := steps[step.ID]; exists {
			return fmt.Errorf("duplicate step id %s", step.ID)
		}
		steps[step.ID] = step
	}
	for _, step := range plan.Steps {
		for _, dependency := range step.DependencyIDs {
			if _, ok := steps[dependency]; !ok {
				return fmt.Errorf("step %s: unknown dependency %s", step.ID, dependency)
			}
			if dependency == step.ID {
				return fmt.Errorf("step %s depends on itself", step.ID)
			}
		}
	}
	state := make(map[string]uint8, len(steps))
	var visit func(string) error
	visit = func(id string) error {
		switch state[id] {
		case 1:
			return fmt.Errorf("plan contains a cycle at %s", id)
		case 2:
			return nil
		}
		state[id] = 1
		for _, dependency := range steps[id].DependencyIDs {
			if err := visit(dependency); err != nil {
				return err
			}
		}
		state[id] = 2
		return nil
	}
	for id := range steps {
		if err := visit(id); err != nil {
			return err
		}
	}
	return nil
}

func ValidatePatch(run *Run, patch PlanPatch) error {
	if patch.BasedOnVersion != run.PlanVersion {
		return errors.New("plan patch is based on a stale plan version")
	}
	for _, id := range patch.CancelPendingStepIDs {
		step, ok := run.Steps[id]
		if !ok {
			return fmt.Errorf("cancel references unknown step %s", id)
		}
		if step.Status != StepPending && step.Status != StepReady && step.Status != StepBlocked {
			return fmt.Errorf("cannot mutate completed or active step %s", id)
		}
	}
	combined := Plan{Version: run.PlanVersion + 1}
	for _, step := range run.Steps {
		combined.Steps = append(combined.Steps, PlannedStep{
			ID: step.ID, Name: step.Name, Type: step.Type, DependencyIDs: step.DependencyIDs,
			ActorID: step.ActorID, RequiredCapability: step.RequiredCapability, RiskLevel: step.RiskLevel,
		})
	}
	combined.Steps = append(combined.Steps, patch.AddSteps...)
	return ValidatePlan(combined)
}

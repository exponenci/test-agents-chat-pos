package planner

import (
	"context"
	"testing"
)

type modelFunc func(context.Context, ModelRequest) ([]byte, error)

func (f modelFunc) Complete(ctx context.Context, request ModelRequest) ([]byte, error) {
	return f(ctx, request)
}
func TestLLMPlanner_RejectsCyclicOutput(t *testing.T) {
	planner := LLMPlanner{Model: modelFunc(func(context.Context, ModelRequest) ([]byte, error) {
		return []byte(`{"steps":[{"id":"a","name":"a","type":"x","actor_id":"actor","dependency_ids":["b"]},{"id":"b","name":"b","type":"x","actor_id":"actor","dependency_ids":["a"]}]}`), nil
	})}
	if _, err := planner.CreatePlan(context.Background(), "w", "goal", []string{"actor"}, nil, nil, ""); err == nil {
		t.Fatal("expected cyclic LLM plan to be rejected")
	}
}

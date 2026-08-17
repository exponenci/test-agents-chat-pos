package runtime

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/sigaziev/agents-chat-pos/internal/artifact"
	"github.com/sigaziev/agents-chat-pos/internal/memory"
	"github.com/sigaziev/agents-chat-pos/internal/model"
	"github.com/sigaziev/agents-chat-pos/internal/persona"
	"github.com/sigaziev/agents-chat-pos/internal/workflow"
)

type chatFunc func(context.Context, []model.Message) (string, error)

func (f chatFunc) Complete(ctx context.Context, messages []model.Message) (string, error) {
	return f(ctx, messages)
}

type personaMemoryFake struct {
	records []memory.Record
	puts    []memory.Record
}

func (m *personaMemoryFake) Search(context.Context, string, string, []memory.Kind, int, time.Time) ([]memory.Record, error) {
	return m.records, nil
}
func (m *personaMemoryFake) Put(_ context.Context, record memory.Record) (memory.Record, error) {
	m.puts = append(m.puts, record)
	return record, nil
}

func TestModelPersonaActor_EnforcesPrivateMemoryScope(t *testing.T) {
	memories := &personaMemoryFake{records: []memory.Record{
		{Subject: "shared", Content: "visible", Attributes: map[string]string{"visibility": "shared"}},
		{Subject: "mine", Content: "visible-private", Attributes: map[string]string{"visibility": "private", "actor_id": "finance"}},
		{Subject: "other", Content: "must-not-leak", Attributes: map[string]string{"visibility": "private", "actor_id": "therapist"}},
	}}
	modelCall := chatFunc(func(_ context.Context, messages []model.Message) (string, error) {
		prompt := messages[0].Content
		if strings.Contains(prompt, "must-not-leak") || !strings.Contains(prompt, "visible-private") || !strings.Contains(prompt, "visible") {
			t.Fatalf("memory scope violated: %s", prompt)
		}
		return "answer", nil
	})
	actor := ModelPersonaActor{Spec: persona.Spec{Name: "Finance", Role: "finance", Instructions: "help"}, Model: modelCall, Memory: memories}
	result, err := actor.Invoke(context.Background(), InvocationContext{Invocation: workflow.InvocationRequest{ID: "inv", WorkspaceID: "workspace", ActorID: "finance", RunID: "run", StepID: "step", Capability: "assistant.respond", Input: []byte(`{"goal":"budget"}`)}, Artifacts: artifact.NewMemoryStore()})
	if err != nil || len(result.ArtifactIDs) != 1 || len(memories.puts) != 1 || memories.puts[0].Attributes["actor_id"] != "finance" {
		t.Fatalf("result=%#v puts=%#v err=%v", result, memories.puts, err)
	}
}

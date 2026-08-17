package runtime

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/sigaziev/agents-chat-pos/internal/artifact"
	"github.com/sigaziev/agents-chat-pos/internal/builtin"
	"github.com/sigaziev/agents-chat-pos/internal/mcp"
	"github.com/sigaziev/agents-chat-pos/internal/workflow"
)

func TestCapabilityActor_MessageSendUsesDependencyMessage(t *testing.T) {
	artifacts := artifact.NewMemoryStore()
	source, _ := json.Marshal(map[string]string{"message": "the actual checklist"})
	stored, err := artifacts.Put("workspace", "run", "source", "routine-coach", "actor.result", "application/json", source)
	if err != nil {
		t.Fatal(err)
	}
	tools := mcp.NewLocalClient()
	builtin.Tools{}.Register(tools)
	result, err := (CapabilityActor{}).Invoke(context.Background(), InvocationContext{Invocation: workflow.InvocationRequest{WorkspaceID: "workspace", RunID: "run", StepID: "deliver", ActorID: "routine-coach", Capability: "message.send", ArtifactIDs: []string{stored.ID}, IdempotencyKey: "delivery"}, Artifacts: artifacts, Capabilities: tools})
	if err != nil {
		t.Fatal(err)
	}
	var output map[string]any
	if err := json.Unmarshal(result.Output, &output); err != nil {
		t.Fatal(err)
	}
	if output["message"] != "the actual checklist" {
		t.Fatalf("output=%s", result.Output)
	}
}

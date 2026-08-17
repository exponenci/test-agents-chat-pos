package builtin

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/sigaziev/agents-chat-pos/internal/mcp"
)

func TestChecklist_IsActionableWithoutModel(t *testing.T) {
	client := mcp.NewLocalClient()
	Tools{}.Register(client)
	result, err := client.Call(context.Background(), mcp.Call{Capability: "routine.checklist.generate", IdempotencyKey: "1"})
	if err != nil {
		t.Fatal(err)
	}
	var output map[string]any
	if json.Unmarshal(result.Content, &output) != nil || output["message"] == "" {
		t.Fatalf("output=%s", result.Content)
	}
}

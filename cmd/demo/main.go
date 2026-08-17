package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/sigaziev/agents-chat-pos/internal/artifact"
	"github.com/sigaziev/agents-chat-pos/internal/capability"
	"github.com/sigaziev/agents-chat-pos/internal/mcp"
	"github.com/sigaziev/agents-chat-pos/internal/planner"
	"github.com/sigaziev/agents-chat-pos/internal/policy"
	agentruntime "github.com/sigaziev/agents-chat-pos/internal/runtime"
	"github.com/sigaziev/agents-chat-pos/internal/workflow"
)

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	registry := capability.NewRegistry()
	tools := mcp.NewLocalClient()
	for _, capabilityID := range []string{"workspace.context.read", "routine.checklist.generate", "message.send"} {
		if err := registry.Put(capability.Capability{ID: capabilityID, Version: "1.0.0", Name: capabilityID, Status: capability.StatusAvailable, RiskLevel: risk(capabilityID), Source: "builtin"}); err != nil {
			panic(err)
		}
		id := capabilityID
		tools.Register(id, mcp.ToolFunc(func(_ context.Context, call mcp.Call) (mcp.Result, error) {
			payload, _ := json.Marshal(map[string]any{"capability": id, "status": "completed", "idempotency_key": call.IdempotencyKey})
			return mcp.Result{Content: payload}, nil
		}))
	}
	repository := workflow.NewMemoryRepository()
	policyEngine := policy.New(policy.Rule{ID: "allow-routine", ActorPattern: "routine-assistant", CapabilityPattern: "*", ActionPattern: "*", Effect: policy.Allow, MaxRiskLevel: 2})
	coordinator := workflow.NewCoordinator(repository, registry, policyEngine)
	runtime := agentruntime.New(artifact.NewMemoryStore(), tools, 32)
	runtime.RegisterActor("routine-assistant", agentruntime.CapabilityActor{})
	runtime.OnResult(coordinator.HandleInvocationResult)
	coordinator.SetInvocationStarter(runtime)
	go func() { _ = runtime.RunWorker(ctx, "demo-worker") }()
	plan := planner.Planner{DefaultActor: "routine-assistant"}.CreatePlan("утренняя рутина")
	run, _, err := coordinator.StartRun("personal-workspace", "утренняя рутина", "demo-user", "demo-morning-1", plan)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		current, getErr := repository.Get(run.WorkspaceID, run.ID)
		if getErr != nil {
			panic(getErr)
		}
		if current.Status == workflow.RunSucceeded {
			output, _ := json.MarshalIndent(current, "", "  ")
			fmt.Println(string(output))
			return
		}
		if current.Status == workflow.RunFailed || current.Status == workflow.RunBlocked || time.Now().After(deadline) {
			output, _ := json.MarshalIndent(current, "", "  ")
			fmt.Fprintln(os.Stderr, string(output))
			os.Exit(1)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func risk(capabilityID string) uint8 {
	if capabilityID == "message.send" {
		return 2
	}
	if capabilityID == "routine.checklist.generate" {
		return 1
	}
	return 0
}

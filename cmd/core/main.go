package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	workflowconnect "github.com/sigaziev/agents-chat-pos/gen/go/pos/workflow/v1/workflowv1connect"
	apiadapter "github.com/sigaziev/agents-chat-pos/internal/api"
	"github.com/sigaziev/agents-chat-pos/internal/artifact"
	"github.com/sigaziev/agents-chat-pos/internal/capability"
	"github.com/sigaziev/agents-chat-pos/internal/mcp"
	"github.com/sigaziev/agents-chat-pos/internal/planner"
	"github.com/sigaziev/agents-chat-pos/internal/policy"
	agentruntime "github.com/sigaziev/agents-chat-pos/internal/runtime"
	"github.com/sigaziev/agents-chat-pos/internal/workflow"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	repository := workflow.NewMemoryRepository()
	registry := capability.NewRegistry()
	tools := mcp.NewLocalClient()
	capabilityIDs := []string{"assistant.respond", "workspace.context.read", "routine.checklist.generate", "message.send", "research.search", "document.write", "code.write", "code.test", "production.deploy"}
	for _, capabilityID := range capabilityIDs {
		risk := uint8(1)
		if capabilityID == "production.deploy" {
			risk = 4
		}
		if err := registry.Put(capability.Capability{ID: capabilityID, Version: "1.0.0", Name: capabilityID, Status: capability.StatusAvailable, RiskLevel: risk, Source: "builtin"}); err != nil {
			log.Fatal(err)
		}
		id := capabilityID
		tools.Register(id, mcp.ToolFunc(func(_ context.Context, call mcp.Call) (mcp.Result, error) {
			payload, _ := json.Marshal(map[string]string{"capability": id, "status": "completed", "idempotency_key": call.IdempotencyKey})
			return mcp.Result{Content: payload}, nil
		}))
	}
	policyEngine := policy.New(policy.Rule{ID: "allow-low-risk", ActorPattern: "*", CapabilityPattern: "*", ActionPattern: "*", Effect: policy.Allow, MaxRiskLevel: 2}, policy.Rule{ID: "approve-deploy", ActorPattern: "*", CapabilityPattern: "production.deploy", ActionPattern: "production.deploy", Effect: policy.RequireApproval, MaxRiskLevel: 4})
	coordinator := workflow.NewCoordinator(repository, registry, policyEngine)
	approvals := policy.NewApprovalStore()
	coordinator.SetApprovalAuthorizer(approvals)
	runtime := agentruntime.New(artifact.NewMemoryStore(), tools, 128)
	runtime.RegisterActor("generalist", agentruntime.CapabilityActor{})
	runtime.OnResult(coordinator.HandleInvocationResult)
	coordinator.SetInvocationStarter(runtime)
	go func() { _ = runtime.RunWorker(ctx, "core-worker") }()
	service := &apiadapter.WorkflowService{Coordinator: coordinator, Repository: repository, Planner: planner.Planner{DefaultActor: "generalist"}}
	mux := http.NewServeMux()
	commandPath, commandHandler := workflowconnect.NewWorkflowCommandServiceHandler(service)
	queryPath, queryHandler := workflowconnect.NewWorkflowQueryServiceHandler(service)
	mux.Handle(commandPath, commandHandler)
	mux.Handle(queryPath, queryHandler)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"healthy": true, "component": "core"})
	})
	address := os.Getenv("POS_HTTP_ADDR")
	if address == "" {
		address = ":8080"
	}
	server := &http.Server{Addr: address, Handler: mux, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	log.Printf("component=core address=%s", address)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

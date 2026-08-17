package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	platformconnect "github.com/sigaziev/agents-chat-pos/gen/go/pos/platform/v1/platformv1connect"
	workflowconnect "github.com/sigaziev/agents-chat-pos/gen/go/pos/workflow/v1/workflowv1connect"
	apiadapter "github.com/sigaziev/agents-chat-pos/internal/api"
	"github.com/sigaziev/agents-chat-pos/internal/artifact"
	"github.com/sigaziev/agents-chat-pos/internal/builtin"
	"github.com/sigaziev/agents-chat-pos/internal/capability"
	"github.com/sigaziev/agents-chat-pos/internal/gateway"
	"github.com/sigaziev/agents-chat-pos/internal/mcp"
	"github.com/sigaziev/agents-chat-pos/internal/model"
	"github.com/sigaziev/agents-chat-pos/internal/persona"
	"github.com/sigaziev/agents-chat-pos/internal/planner"
	"github.com/sigaziev/agents-chat-pos/internal/policy"
	"github.com/sigaziev/agents-chat-pos/internal/postgres"
	agentruntime "github.com/sigaziev/agents-chat-pos/internal/runtime"
	"github.com/sigaziev/agents-chat-pos/internal/security"
	"github.com/sigaziev/agents-chat-pos/internal/workflow"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	mode := env("POS_CORE_MODE", "memory")
	var repository workflow.Repository
	var durablePool *pgxpool.Pool
	var closeDatabase func()
	if mode == "durable" {
		pool, err := postgres.Open(ctx, os.Getenv("POS_DATABASE_URL"))
		if err != nil {
			log.Fatal(err)
		}
		durablePool = pool
		closeDatabase = pool.Close
		repository = workflow.NewPostgresRepository(pool)
	} else {
		closeDatabase = func() {}
		repository = workflow.NewMemoryRepository()
	}
	defer closeDatabase()
	registry := capability.NewRegistry()
	tools := mcp.NewLocalClient()
	if err := builtin.RegisterCapabilities(registry); err != nil {
		log.Fatal(err)
	}
	builtin.Tools{Pool: durablePool}.Register(tools)
	remoteBindings, err := mcp.ParseBindings(os.Getenv("POS_MCP_BINDINGS_JSON"))
	if err != nil {
		log.Fatal(err)
	}
	for _, binding := range remoteBindings {
		risk := binding.RiskLevel
		if risk == 0 {
			risk = 2
		}
		if err := registry.Put(capability.Capability{ID: binding.Capability, Version: "1.0.0", Name: binding.Capability, Status: capability.StatusAvailable, RiskLevel: risk, Source: "mcp"}); err != nil {
			log.Fatal(err)
		}
	}
	policyEngine := defaultPolicy()
	coordinator := workflow.NewCoordinator(repository, registry, policyEngine)
	if mode == "durable" {
		coordinator.SetApprovalAuthorizer(policy.NewPostgresApprovalStore(durablePool))
	} else {
		coordinator.SetApprovalAuthorizer(policy.NewApprovalStore())
	}
	actorAccounts, err := gateway.LoadActorAccounts(os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	gatewayURL := env("POS_GATEWAY_URL", "http://localhost:8081")
	dispatcher := gateway.NotificationDispatcher{Sender: gateway.RemoteSender{Client: platformconnect.NewGatewayCommandServiceClient(security.Client(os.Getenv("POS_INTERNAL_AUTH_TOKEN")), gatewayURL)}, ActorAccounts: actorAccounts}
	notificationQueue := make(chan workflow.Notification, 256)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case notification := <-notificationQueue:
				deliveryCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
				err := dispatcher.Handle(deliveryCtx, notification)
				cancel()
				if err != nil {
					log.Printf("notification run=%s kind=%s: %v", notification.Run.ID, notification.Kind, err)
				}
			}
		}
	}()
	coordinator.SetNotifier(func(notification workflow.Notification) {
		select {
		case notificationQueue <- notification:
		default:
			log.Printf("notification queue full run=%s kind=%s", notification.Run.ID, notification.Kind)
		}
	})
	coordinator.SetApprovalNotifier(func(workspaceID, runID, stepID, token, argsHash string) {
		run, getErr := repository.Get(workspaceID, runID)
		if getErr != nil {
			log.Printf("approval notification run=%s: %v", runID, getErr)
			return
		}
		step := run.Steps[stepID]
		if step == nil {
			return
		}
		deliveryCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if err := dispatcher.Approval(deliveryCtx, run, stepID, step.ActorID, token, argsHash); err != nil {
			log.Printf("approval notification run=%s: %v", runID, err)
		}
	})
	if mode == "durable" {
		invocations := agentruntime.NewPostgresInvocationStore(durablePool, 16)
		coordinator.SetInvocationStarter(invocations)
		results, err := invocations.Undispatched(ctx, 10000)
		if err != nil {
			log.Fatal(err)
		}
		for _, result := range results {
			if dispatchErr := coordinator.HandleInvocationResult(result); dispatchErr != nil && !errors.Is(dispatchErr, workflow.ErrRunNotFound) {
				log.Fatal(dispatchErr)
			}
			if markErr := invocations.MarkDispatched(ctx, result.InvocationID); markErr != nil {
				log.Fatal(markErr)
			}
		}
		if err := coordinator.RecoverDurable(); err != nil {
			log.Fatal(err)
		}
	} else {
		runtime := agentruntime.New(artifact.NewMemoryStore(), tools, 128)
		team := persona.DefaultTeam()
		for _, actorID := range actorIDs(os.Getenv("POS_ACTOR_IDS")) {
			spec, ok := team[actorID]
			if !ok {
				spec = persona.Spec{ID: actorID, Version: 1, Name: actorID, Role: "specialist", Instructions: "Complete assigned work within policy boundaries.", SerializeByActor: true}
			}
			runtime.RegisterActor(actorID, agentruntime.PersonaActor{Spec: spec})
		}
		runtime.OnResult(coordinator.HandleInvocationResult)
		coordinator.SetInvocationStarter(runtime)
		go func() { _ = runtime.RunWorker(ctx, "core-worker") }()
	}
	configuredActors := actorIDs(os.Getenv("POS_ACTOR_IDS"))
	service := &apiadapter.WorkflowService{Coordinator: coordinator, Repository: repository, Planner: planner.Planner{DefaultActor: "generalist", AvailableActors: configuredActors, Timezone: env("POS_DEFAULT_TIMEZONE", "Europe/Moscow")}, ActorIDs: configuredActors, CapabilityIDs: registry.IDs()}
	if os.Getenv("POS_LLM_PLAN_ENABLED") == "true" {
		if os.Getenv("POS_LLM_BASE_URL") == "" || os.Getenv("POS_LLM_MODEL") == "" || os.Getenv("POS_LLM_API_KEY") == "" {
			log.Fatal("POS_LLM_BASE_URL, POS_LLM_MODEL and POS_LLM_API_KEY are required for LLM planning")
		}
		chat := model.OpenAICompatible{BaseURL: os.Getenv("POS_LLM_BASE_URL"), Model: os.Getenv("POS_LLM_MODEL"), APIKey: os.Getenv("POS_LLM_API_KEY"), HTTPClient: &http.Client{Timeout: 2 * time.Minute}}
		service.LLMPlanner = &planner.LLMPlanner{Model: planner.ChatModelAdapter{Chat: chat}}
	}
	mux := http.NewServeMux()
	commandPath, commandHandler := workflowconnect.NewWorkflowCommandServiceHandler(service)
	queryPath, queryHandler := workflowconnect.NewWorkflowQueryServiceHandler(service)
	mux.Handle(commandPath, commandHandler)
	mux.Handle(queryPath, queryHandler)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"healthy": true, "component": "core", "mode": mode})
	})
	address := os.Getenv("POS_HTTP_ADDR")
	if address == "" {
		address = ":8080"
	}
	server := &http.Server{Addr: address, Handler: security.Bearer(mux, os.Getenv("POS_INTERNAL_AUTH_TOKEN")), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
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

func defaultPolicy() *policy.Engine {
	rules := []policy.Rule{{ID: "allow-low-risk", ActorPattern: "*", CapabilityPattern: "*", ActionPattern: "*", Effect: policy.Allow, MaxRiskLevel: 2}}
	for _, capabilityID := range []string{"booking.create", "broker.order.place", "gmail.send", "shopping.checkout", "production.deploy"} {
		rules = append(rules, policy.Rule{ID: "approve-" + capabilityID, ActorPattern: "*", CapabilityPattern: capabilityID, ActionPattern: "*", Effect: policy.RequireApproval, MaxRiskLevel: 4})
	}
	return policy.New(rules...)
}

func actorIDs(configured string) []string {
	seen := make(map[string]bool)
	var result []string
	for _, raw := range strings.Split(configured, ",") {
		actorID := strings.TrimSpace(raw)
		if actorID != "" && !seen[actorID] {
			seen[actorID] = true
			result = append(result, actorID)
		}
	}
	if len(result) == 0 {
		return []string{"generalist"}
	}
	return result
}

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

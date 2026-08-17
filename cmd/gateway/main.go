package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"time"

	"connectrpc.com/connect"
	workflowv1 "github.com/sigaziev/agents-chat-pos/gen/go/pos/workflow/v1"
	workflowconnect "github.com/sigaziev/agents-chat-pos/gen/go/pos/workflow/v1/workflowv1connect"
	"github.com/sigaziev/agents-chat-pos/internal/gateway"
)

type staticResolver struct{ workspaceID, userID string }

func (r staticResolver) Resolve(context.Context, gateway.Identity) (string, string, error) {
	return r.workspaceID, r.userID, nil
}

type workflowStarter struct {
	client  workflowconnect.WorkflowCommandServiceClient
	actorID string
}

func (s workflowStarter) Start(ctx context.Context, workspaceID, userID, goal, idempotencyKey string) (string, bool, error) {
	response, err := s.client.StartRun(ctx, connect.NewRequest(&workflowv1.StartRunRequest{WorkspaceId: workspaceID, Goal: goal, ActorId: s.actorID, IdempotencyKey: idempotencyKey}))
	if err != nil {
		return "", false, err
	}
	return response.Msg.GetRun().GetId(), false, nil
}

func main() {
	coreURL := env("POS_CORE_URL", "http://localhost:8080")
	workspaceID := env("POS_DEFAULT_WORKSPACE_ID", "00000000000000000000000000000001")
	userID := env("POS_DEFAULT_USER_ID", "telegram-user")
	actorID := env("POS_DEFAULT_ACTOR_ID", "generalist")
	client := workflowconnect.NewWorkflowCommandServiceClient(http.DefaultClient, coreURL)
	service := gateway.New(staticResolver{workspaceID: workspaceID, userID: userID}, workflowStarter{client: client, actorID: actorID})
	service.RegisterTransport("telegram", gateway.TelegramTransport{Token: os.Getenv("TELEGRAM_BOT_TOKEN"), HTTPClient: http.DefaultClient})
	mux := http.NewServeMux()
	mux.Handle("/telegram/webhook", gateway.TelegramWebhook{Service: service, Secret: os.Getenv("TELEGRAM_WEBHOOK_SECRET")})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"healthy": true, "component": "gateway", "telegram_configured": os.Getenv("TELEGRAM_BOT_TOKEN") != ""})
	})
	address := env("POS_HTTP_ADDR", ":8081")
	server := &http.Server{Addr: address, Handler: mux, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	log.Printf("component=gateway address=%s", address)
	log.Fatal(server.ListenAndServe())
}
func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

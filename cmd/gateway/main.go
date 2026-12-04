package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sort"
	"syscall"
	"time"

	"connectrpc.com/connect"
	commonv1 "github.com/sigaziev/agents-chat-pos/gen/go/pos/common/v1"
	platformconnect "github.com/sigaziev/agents-chat-pos/gen/go/pos/platform/v1/platformv1connect"
	workflowv1 "github.com/sigaziev/agents-chat-pos/gen/go/pos/workflow/v1"
	workflowconnect "github.com/sigaziev/agents-chat-pos/gen/go/pos/workflow/v1/workflowv1connect"
	apiadapter "github.com/sigaziev/agents-chat-pos/internal/api"
	"github.com/sigaziev/agents-chat-pos/internal/gateway"
	"github.com/sigaziev/agents-chat-pos/internal/postgres"
	"github.com/sigaziev/agents-chat-pos/internal/security"
)

type staticResolver struct{ workspaceID, userID string }

func (r staticResolver) Resolve(context.Context, gateway.Identity, string) (string, string, error) {
	return r.workspaceID, r.userID, nil
}

type workflowStarter struct {
	client workflowconnect.WorkflowCommandServiceClient
}

func (s workflowStarter) Start(ctx context.Context, workspaceID, userID, actorID, goal, idempotencyKey string, identity gateway.Identity) (string, bool, error) {
	conversation := &commonv1.ConversationRef{Provider: identity.Provider, ProviderAccountId: identity.ProviderAccountID, ExternalUserId: identity.ExternalUserID, ExternalChatId: identity.ExternalChatID, ExternalThreadId: identity.ExternalThreadID, Mode: identity.ConversationMode}
	response, err := s.client.StartRun(ctx, connect.NewRequest(&workflowv1.StartRunRequest{WorkspaceId: workspaceID, Goal: goal, ActorId: actorID, IdempotencyKey: idempotencyKey, Conversation: conversation}))
	if err != nil {
		return "", false, err
	}
	return response.Msg.GetRun().GetId(), false, nil
}

func (s workflowStarter) Approve(ctx context.Context, workspaceID, runID, stepID, token string) error {
	_, err := s.client.ApproveStep(ctx, connect.NewRequest(&workflowv1.ApproveStepRequest{WorkspaceId: workspaceID, RunId: runID, StepId: stepID, ApprovalToken: token}))
	return err
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	coreURL := env("POS_CORE_URL", "http://localhost:8080")
	workspaceID := env("POS_DEFAULT_WORKSPACE_ID", "00000000000000000000000000000001")
	userID := env("POS_DEFAULT_USER_ID", "telegram-user")
	client := workflowconnect.NewWorkflowCommandServiceClient(security.Client(os.Getenv("POS_INTERNAL_AUTH_TOKEN")), coreURL)
	var resolver gateway.Resolver = staticResolver{workspaceID: workspaceID, userID: userID}
	var state gateway.StateStore
	var durableState *gateway.PostgresState
	if databaseURL := os.Getenv("POS_DATABASE_URL"); databaseURL != "" {
		pool, openErr := postgres.Open(ctx, databaseURL)
		if openErr != nil {
			log.Fatal(openErr)
		}
		defer pool.Close()
		resolver = gateway.NewPostgresResolver(pool, workspaceID, userID)
		durableState = gateway.NewPostgresState(pool)
		state = durableState
	}
	resolver = gateway.AccessResolver{Next: resolver, AllowedIDs: gateway.ParseAllowedUsers(os.Getenv("POS_ALLOWED_PROVIDER_USER_IDS")), Required: os.Getenv("POS_REQUIRE_PROVIDER_ALLOWLIST") == "true"}
	service := gateway.NewWithState(resolver, workflowStarter{client: client}, state)
	if durableState != nil {
		audit := security.NewAuditLog(durableState.Pool())
		service.SetAuditor(func(ctx context.Context, event gateway.AuditEvent) {
			if auditErr := audit.Record(ctx, security.AuditEntry{WorkspaceID: event.WorkspaceID, PrincipalType: "provider_user", PrincipalID: event.PrincipalID, Action: event.Action, ResourceType: "run", ResourceID: event.ResourceID, Outcome: event.Outcome, Details: event.Details}); auditErr != nil {
				log.Printf("audit: %v", auditErr)
			}
		})
	}
	mux := http.NewServeMux()
	var bots []gateway.TelegramBotConfig
	ingressMode := env("POS_TELEGRAM_INGRESS_MODE", "webhook")
	groupRouting := env("POS_TELEGRAM_GROUP_ROUTING", "mentioned")
	if os.Getenv("POS_DEV_GATEWAY_ENABLED") != "true" {
		if ingressMode != "webhook" && ingressMode != "polling" {
			log.Fatalf("POS_TELEGRAM_INGRESS_MODE must be webhook or polling, got %q", ingressMode)
		}
		if groupRouting != "mentioned" && groupRouting != "all" {
			log.Fatalf("POS_TELEGRAM_GROUP_ROUTING must be mentioned or all, got %q", groupRouting)
		}
		loadedBots, loadErr := gateway.LoadTelegramBotsForIngress(os.Getenv, ingressMode == "webhook")
		if loadErr != nil {
			log.Fatal(loadErr)
		}
		bots = loadedBots
	}
	botHealth := make([]map[string]any, 0, len(bots))
	for _, bot := range bots {
		transport := gateway.TelegramTransport{Token: bot.Token, HTTPClient: http.DefaultClient}
		var botInfo gateway.TelegramBotInfo
		if os.Getenv("POS_TELEGRAM_VERIFY_ON_START") == "true" || groupRouting == "mentioned" {
			var verifyErr error
			botInfo, verifyErr = gateway.TelegramGetMe(ctx, bot.Token, &http.Client{Timeout: 10 * time.Second})
			if verifyErr != nil {
				// Transport errors can include the request URL, whose path contains the
				// bot token. Do not log provider errors verbatim.
				log.Fatalf("telegram bot %s verification failed; check network connectivity and bot credentials", bot.ID)
			}
		}
		if err := service.RegisterRoute("telegram", bot.ID, bot.ActorID, transport); err != nil {
			log.Fatal(err)
		}
		limiter := gateway.NewTokenBucketLimiter(1, 5)
		groupFilter := gateway.TelegramGroupFilter{Mode: groupRouting, Username: botInfo.Username, BotUserID: botInfo.ID}
		switch ingressMode {
		case "webhook":
			mux.Handle("/telegram/webhook/"+bot.ID, gateway.TelegramWebhook{Service: service, ProviderAccountID: bot.ID, Secret: bot.WebhookSecret, Limiter: limiter, GroupFilter: groupFilter})
		case "polling":
			if env("POS_TELEGRAM_POLLING_DELETE_WEBHOOK", "true") == "true" {
				if err := gateway.TelegramDeleteWebhook(ctx, bot.Token, &http.Client{Timeout: 10 * time.Second}); err != nil {
					log.Fatalf("telegram bot %s could not switch to polling; check network connectivity and bot credentials", bot.ID)
				}
			}
			poller := gateway.TelegramPoller{Service: service, ProviderAccountID: bot.ID, Token: bot.Token, Limiter: limiter, GroupFilter: groupFilter, HTTPClient: http.DefaultClient, TimeoutSeconds: telegramPollTimeout()}
			go runTelegramPoller(ctx, bot.ID, poller)
		}
		botHealth = append(botHealth, map[string]any{"id": bot.ID, "actor_id": bot.ActorID, "display_name": bot.DisplayName})
		log.Printf("component=gateway telegram_bot=%s actor=%s ingress=%s", bot.ID, bot.ActorID, ingressMode)
	}
	if os.Getenv("POS_DEV_GATEWAY_ENABLED") == "true" {
		devTransport := gateway.NewDevTransport()
		actorAccounts, loadErr := gateway.LoadActorAccounts(os.Getenv)
		if loadErr != nil {
			log.Fatal(loadErr)
		}
		for actorID, accountID := range actorAccounts {
			if err := service.RegisterRoute("dev", accountID, actorID, devTransport); err != nil {
				log.Fatal(err)
			}
		}
		dev := gateway.DevHandler{Service: service, Transport: devTransport}
		mux.HandleFunc("POST /dev/messages/{bot_id}", dev.Ingest)
		mux.HandleFunc("GET /dev/outbox", dev.Outbox)
		log.Printf("component=gateway dev_transport=true routes=%d", len(actorAccounts))
	}
	if durableState != nil {
		go func() {
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					if _, retryErr := service.RetryPending(ctx, durableState, "gateway-1", 100); retryErr != nil {
						log.Printf("gateway delivery retry: %v", retryErr)
					}
				}
			}
		}()
	}
	gatewayPath, gatewayHandler := platformconnect.NewGatewayCommandServiceHandler(&apiadapter.GatewayService{Gateway: service})
	mux.Handle(gatewayPath, security.Bearer(gatewayHandler, os.Getenv("POS_INTERNAL_AUTH_TOKEN")))
	sort.Slice(botHealth, func(i, j int) bool { return botHealth[i]["id"].(string) < botHealth[j]["id"].(string) })
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"healthy": true, "component": "gateway", "telegram_bot_count": len(botHealth), "telegram_bots": botHealth})
	})
	address := env("POS_HTTP_ADDR", ":8081")
	server := &http.Server{Addr: address, Handler: mux, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	log.Printf("component=gateway address=%s", address)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

func telegramPollTimeout() int {
	value := env("POS_TELEGRAM_POLL_TIMEOUT_SECONDS", "30")
	var seconds int
	if _, err := fmt.Sscanf(value, "%d", &seconds); err != nil || seconds < 1 || seconds > 50 {
		log.Fatalf("POS_TELEGRAM_POLL_TIMEOUT_SECONDS must be between 1 and 50, got %q", value)
	}
	return seconds
}

func runTelegramPoller(ctx context.Context, botID string, poller gateway.TelegramPoller) {
	for {
		if err := poller.Run(ctx); err != nil {
			// Never include provider errors: URL-bearing errors may contain the
			// bot token. A reconnect replays safely through durable idempotency.
			log.Printf("telegram bot %s polling failed; retrying", botID)
		} else {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

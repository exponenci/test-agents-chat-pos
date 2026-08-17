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

	"connectrpc.com/connect"
	commonv1 "github.com/sigaziev/agents-chat-pos/gen/go/pos/common/v1"
	workflowv1 "github.com/sigaziev/agents-chat-pos/gen/go/pos/workflow/v1"
	workflowconnect "github.com/sigaziev/agents-chat-pos/gen/go/pos/workflow/v1/workflowv1connect"
	"github.com/sigaziev/agents-chat-pos/internal/eventstore"
	posnats "github.com/sigaziev/agents-chat-pos/internal/nats"
	"github.com/sigaziev/agents-chat-pos/internal/postgres"
	"github.com/sigaziev/agents-chat-pos/internal/scheduler"
	"github.com/sigaziev/agents-chat-pos/internal/security"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	pool, err := postgres.Open(ctx, os.Getenv("POS_DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()
	var bus *posnats.JetStream
	for attempt := 0; attempt < 30; attempt++ {
		bus, err = posnats.Open(os.Getenv("POS_NATS_URL"))
		if err == nil {
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
	if err != nil {
		log.Fatal(err)
	}
	defer bus.Close()
	if err := bus.EnsureStreams(); err != nil {
		log.Fatal(err)
	}
	events := eventstore.NewPostgres(pool)
	schedules := scheduler.NewPostgres(pool)
	workflowClient := workflowconnect.NewWorkflowCommandServiceClient(security.Client(os.Getenv("POS_INTERNAL_AUTH_TOKEN")), env("POS_CORE_URL", "http://localhost:8080"))
	dispatchSchedule := func(ctx context.Context, schedule scheduler.Schedule) error {
		if schedule.Command.Type != "workflow.start" {
			return nil
		}
		var command scheduler.ScheduledRun
		if err := json.Unmarshal(schedule.Command.Payload, &command); err != nil {
			return err
		}
		conversation := command.Conversation
		_, err := workflowClient.StartRun(ctx, connect.NewRequest(&workflowv1.StartRunRequest{WorkspaceId: schedule.WorkspaceID, ActorId: command.ActorID, Goal: command.Goal, IdempotencyKey: "schedule:" + schedule.ID + ":" + schedule.NextFireAt.UTC().Format(time.RFC3339), Conversation: &commonv1.ConversationRef{Provider: conversation["provider"], ProviderAccountId: conversation["provider_account_id"], ExternalUserId: conversation["external_user_id"], ExternalChatId: conversation["external_chat_id"], ExternalThreadId: conversation["external_thread_id"], Mode: conversation["mode"]}}))
		return err
	}
	go func() {
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := events.FlushOutbox(ctx, bus, 100); err != nil {
					log.Printf("outbox flush: %v", err)
				}
			}
		}
	}()
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if _, err := schedules.DispatchDue(ctx, "runtime-1", 100, dispatchSchedule); err != nil {
					log.Printf("scheduler: %v", err)
				}
			}
		}
	}()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		dbHealthy := pool.Ping(context.Background()) == nil
		status := http.StatusOK
		if !dbHealthy || !bus.Healthy() {
			status = http.StatusServiceUnavailable
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]bool{"postgres": dbHealthy, "jetstream": bus.Healthy()})
	})
	address := os.Getenv("POS_HTTP_ADDR")
	if address == "" {
		address = ":8082"
	}
	server := &http.Server{Addr: address, Handler: mux, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	log.Printf("component=runtime address=%s", address)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

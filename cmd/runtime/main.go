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

	"github.com/sigaziev/agents-chat-pos/internal/eventstore"
	posnats "github.com/sigaziev/agents-chat-pos/internal/nats"
	"github.com/sigaziev/agents-chat-pos/internal/postgres"
	"github.com/sigaziev/agents-chat-pos/internal/scheduler"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	pool, err := postgres.Open(ctx, os.Getenv("POS_DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()
	bus, err := posnats.Open(os.Getenv("POS_NATS_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer bus.Close()
	if err := bus.EnsureStreams(); err != nil {
		log.Fatal(err)
	}
	events := eventstore.NewPostgres(pool)
	schedules := scheduler.NewPostgres(pool)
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
				if _, err := schedules.EnqueueDue(ctx, 100); err != nil {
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

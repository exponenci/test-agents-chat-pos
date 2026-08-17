package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type echoInput struct {
	Value any `json:"value"`
}

type echoOutput struct {
	Value          any    `json:"value"`
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

func main() {
	server := mcp.NewServer(&mcp.Implementation{Name: "pos-test-capabilities", Version: "1.0.0"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "test.echo", Description: "Idempotent test capability"}, func(_ context.Context, request *mcp.CallToolRequest, input echoInput) (*mcp.CallToolResult, echoOutput, error) {
		key, _ := request.Params.Meta["pos/idempotency_key"].(string)
		return &mcp.CallToolResult{}, echoOutput{Value: input.Value, IdempotencyKey: key}, nil
	})
	mux := http.NewServeMux()
	mux.Handle("/mcp", mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true}))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"healthy": true, "protocol": "MCP 2026-07-28", "stateless": true})
	})
	address := os.Getenv("POS_HTTP_ADDR")
	if address == "" {
		address = ":8084"
	}
	httpServer := &http.Server{Addr: address, Handler: mux, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	log.Printf("component=mcp address=%s", address)
	log.Fatal(httpServer.ListenAndServe())
}

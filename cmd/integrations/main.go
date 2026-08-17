package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/sigaziev/agents-chat-pos/internal/integrations"
)

type emptyInput struct{}
type calendarCreateInput struct{ Title, Start, End, Timezone string }
type searchInput struct{ Query string }
type draftInput struct{ To, Subject, Body string }
type cartInput struct {
	Query    string
	Quantity int
}
type quotesInput struct{ Instruments []string }
type orderInput struct {
	Instrument, Direction string
	Quantity              int
	Price                 float64
}
type bookingInput struct{ Request, Option string }

func main() {
	mode := env("POS_INTEGRATIONS_MODE", "mock")
	if mode != "mock" {
		log.Fatalf("unsupported integrations mode %q; configure remote live MCP bindings instead", mode)
	}
	state := integrations.NewMock()
	server := mcp.NewServer(&mcp.Implementation{Name: "pos-reference-integrations", Version: "1.0.0"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "calendar.events.list", Description: "List calendar events"}, func(_ context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{}, map[string]any{"events": state.ListEvents(), "mode": "mock"}, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "calendar.event.create", Description: "Create an idempotent calendar event"}, func(_ context.Context, r *mcp.CallToolRequest, input calendarCreateInput) (*mcp.CallToolResult, any, error) {
		event, duplicate, err := state.CreateEvent(input.Title, input.Start, input.End, input.Timezone, key(r))
		return &mcp.CallToolResult{}, map[string]any{"event": event, "duplicate": duplicate, "mode": "mock"}, err
	})
	mcp.AddTool(server, &mcp.Tool{Name: "gmail.search", Description: "Search mail without changing it"}, func(_ context.Context, _ *mcp.CallToolRequest, input searchInput) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{}, map[string]any{"messages": state.SearchMail(input.Query), "mode": "mock"}, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "gmail.draft.create", Description: "Create an idempotent email draft"}, func(_ context.Context, r *mcp.CallToolRequest, input draftInput) (*mcp.CallToolResult, any, error) {
		draft, duplicate, err := state.CreateDraft(input.To, input.Subject, input.Body, key(r))
		return &mcp.CallToolResult{}, map[string]any{"draft": draft, "duplicate": duplicate, "mode": "mock"}, err
	})
	mcp.AddTool(server, &mcp.Tool{Name: "browser.research", Description: "Research products or services; mock mode never visits the public internet"}, func(_ context.Context, _ *mcp.CallToolRequest, input searchInput) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{}, map[string]any{"results": state.Research(input.Query), "mode": "mock", "requires_live_browser": true}, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "shopping.cart.build", Description: "Build a reversible proposed cart without checkout"}, func(_ context.Context, r *mcp.CallToolRequest, input cartInput) (*mcp.CallToolResult, any, error) {
		if input.Quantity < 1 {
			input.Quantity = 1
		}
		return &mcp.CallToolResult{}, map[string]any{"cart_id": "mock-cart-" + shortKey(key(r)), "items": state.Research(input.Query), "quantity": input.Quantity, "status": "proposed", "checkout_performed": false, "mode": "mock"}, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "booking.create", Description: "Create a mock appointment booking; real providers require approval and reconciliation"}, func(_ context.Context, r *mcp.CallToolRequest, input bookingInput) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{}, map[string]any{"booking_id": "mock-booking-" + shortKey(key(r)), "request": input.Request, "option": input.Option, "status": "confirmed-mock", "real_booking": false, "mode": "mock"}, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "market.quotes.read", Description: "Read delayed reference quotes in mock mode"}, func(_ context.Context, _ *mcp.CallToolRequest, input quotesInput) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{}, map[string]any{"quotes": state.Quotes(input.Instruments), "delayed": true, "mode": "mock"}, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "broker.portfolio.read", Description: "Read the sandbox portfolio"}, func(_ context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{}, map[string]any{"positions": []any{}, "cash_rub": 1000000, "mode": "sandbox-mock"}, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "broker.order.place", Description: "Place an idempotent sandbox-only order"}, func(_ context.Context, r *mcp.CallToolRequest, input orderInput) (*mcp.CallToolResult, any, error) {
		order, duplicate, err := state.PlaceSandboxOrder(input.Instrument, input.Direction, input.Quantity, input.Price, key(r))
		return &mcp.CallToolResult{}, map[string]any{"order": order, "duplicate": duplicate, "real_money": false, "mode": "sandbox-mock"}, err
	})
	mux := http.NewServeMux()
	mux.Handle("/mcp", mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true}))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"healthy": true, "component": "integrations", "mode": mode, "live_credentials": false})
	})
	address := env("POS_HTTP_ADDR", ":8085")
	httpServer := &http.Server{Addr: address, Handler: mux, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	log.Printf("component=integrations address=%s mode=%s", address, mode)
	log.Fatal(httpServer.ListenAndServe())
}

func key(request *mcp.CallToolRequest) string {
	value, _ := request.Params.Meta["pos/idempotency_key"].(string)
	return value
}
func shortKey(value string) string {
	value = strings.ReplaceAll(value, ":", "-")
	if len(value) > 24 {
		return value[len(value)-24:]
	}
	return value
}
func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

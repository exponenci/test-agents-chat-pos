package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestRemoteClient_CallsStatelessMCPAndForwardsIdempotency(t *testing.T) {
	server := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "test", Version: "1"}, nil)
	type input struct {
		Value string `json:"value"`
	}
	type output struct{ Value, Key string }
	sdkmcp.AddTool(server, &sdkmcp.Tool{Name: "echo"}, func(_ context.Context, request *sdkmcp.CallToolRequest, in input) (*sdkmcp.CallToolResult, output, error) {
		key, _ := request.Params.Meta["pos/idempotency_key"].(string)
		return &sdkmcp.CallToolResult{}, output{Value: in.Value, Key: key}, nil
	})
	handler := sdkmcp.NewStreamableHTTPHandler(func(*http.Request) *sdkmcp.Server { return server }, &sdkmcp.StreamableHTTPOptions{Stateless: true})
	httpClient := &http.Client{Transport: handlerRoundTripper{handler: handler}}
	client := NewRemoteClient()
	if err := client.Register("test.echo", RemoteBinding{Endpoint: "http://mcp.test", ToolName: "echo", HTTPClient: httpClient}); err != nil {
		t.Fatal(err)
	}
	result, err := client.Call(context.Background(), Call{Capability: "test.echo", Tool: "echo", Arguments: json.RawMessage(`{"value":"hello"}`), IdempotencyKey: "once"})
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(result.Content, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["Value"] != "hello" || decoded["Key"] != "once" {
		t.Fatalf("unexpected result: %s", result.Content)
	}
}

type handlerRoundTripper struct{ handler http.Handler }

func (r handlerRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	recorder := httptest.NewRecorder()
	r.handler.ServeHTTP(recorder, request)
	return recorder.Result(), nil
}

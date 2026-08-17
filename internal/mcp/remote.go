package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

type RemoteBinding struct {
	Endpoint, ToolName string
	HTTPClient         *http.Client
}
type RemoteClient struct {
	mu       sync.RWMutex
	bindings map[string]RemoteBinding
}

func NewRemoteClient() *RemoteClient { return &RemoteClient{bindings: make(map[string]RemoteBinding)} }
func (c *RemoteClient) Register(capability string, binding RemoteBinding) error {
	if capability == "" || binding.Endpoint == "" || binding.ToolName == "" {
		return errors.New("invalid MCP binding")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.bindings[capability] = binding
	return nil
}
func (c *RemoteClient) Has(capability string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	_, ok := c.bindings[capability]
	return ok
}
func (c *RemoteClient) Call(ctx context.Context, call Call) (Result, error) {
	c.mu.RLock()
	binding, ok := c.bindings[call.Capability]
	c.mu.RUnlock()
	if !ok {
		return Result{}, errors.New("MCP capability not bound")
	}
	var arguments any = map[string]any{}
	if len(call.Arguments) > 0 {
		if err := json.Unmarshal(call.Arguments, &arguments); err != nil {
			return Result{}, err
		}
	}
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "pos-agent-runtime", Version: "1.0.0"}, nil)
	transport := &sdkmcp.StreamableClientTransport{Endpoint: binding.Endpoint, HTTPClient: binding.HTTPClient, DisableStandaloneSSE: true, MaxRetries: 2}
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		return Result{}, err
	}
	defer session.Close()
	response, err := session.CallTool(ctx, &sdkmcp.CallToolParams{Meta: sdkmcp.Meta{"pos/idempotency_key": call.IdempotencyKey}, Name: binding.ToolName, Arguments: arguments})
	if err != nil {
		return Result{}, err
	}
	content := response.StructuredContent
	if content == nil {
		content = response.Content
	}
	encoded, err := json.Marshal(content)
	if err != nil {
		return Result{}, err
	}
	if response.IsError {
		return Result{}, errors.New(string(encoded))
	}
	return Result{Content: encoded, Meta: map[string]string{"transport": "streamable-http", "protocol": "2026-07-28"}}, nil
}

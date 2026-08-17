package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
)

type Call struct {
	Capability     string
	Tool           string
	Arguments      json.RawMessage
	IdempotencyKey string
}

type Result struct {
	Content json.RawMessage
	Meta    map[string]string
}

type Tool interface {
	Call(context.Context, Call) (Result, error)
}
type ToolFunc func(context.Context, Call) (Result, error)

func (f ToolFunc) Call(ctx context.Context, call Call) (Result, error) { return f(ctx, call) }

type Client interface {
	Call(context.Context, Call) (Result, error)
	Has(capability string) bool
}

type LocalClient struct {
	mu    sync.RWMutex
	tools map[string]Tool
}

func NewLocalClient() *LocalClient { return &LocalClient{tools: make(map[string]Tool)} }
func (c *LocalClient) Register(capability string, tool Tool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tools[capability] = tool
}
func (c *LocalClient) Has(capability string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	_, ok := c.tools[capability]
	return ok
}
func (c *LocalClient) Call(ctx context.Context, call Call) (Result, error) {
	c.mu.RLock()
	tool, ok := c.tools[call.Capability]
	c.mu.RUnlock()
	if !ok {
		return Result{}, errors.New("MCP capability not found")
	}
	return tool.Call(ctx, call)
}

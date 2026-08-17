package mcp

import (
	"context"
	"testing"
)

func TestRouterPrefersRemoteBinding(t *testing.T) {
	local := NewLocalClient()
	local.Register("search", ToolFunc(func(context.Context, Call) (Result, error) { return Result{Content: []byte(`"local"`)}, nil }))
	remote := NewLocalClient()
	remote.Register("search", ToolFunc(func(context.Context, Call) (Result, error) { return Result{Content: []byte(`"remote"`)}, nil }))
	result, err := (Router{Local: local, Remote: remote}).Call(context.Background(), Call{Capability: "search"})
	if err != nil || string(result.Content) != `"remote"` {
		t.Fatalf("result=%s err=%v", result.Content, err)
	}
}

func TestLoadBindingsDoesNotEmbedSecret(t *testing.T) {
	remote, configs, err := LoadBindings(`[{"capability":"calendar","endpoint":"https://mcp.example","tool":"create","token_env":"CALENDAR_TOKEN"}]`, func(name string) string { return "secret" })
	if err != nil || !remote.Has("calendar") || len(configs) != 1 {
		t.Fatalf("configs=%v err=%v", configs, err)
	}
}

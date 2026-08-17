package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
)

type Router struct {
	Local  Client
	Remote Client
}

func (r Router) Has(capability string) bool {
	return r.Remote != nil && r.Remote.Has(capability) || r.Local != nil && r.Local.Has(capability)
}

func (r Router) Call(ctx context.Context, call Call) (Result, error) {
	if r.Remote != nil && r.Remote.Has(call.Capability) {
		return r.Remote.Call(ctx, call)
	}
	if r.Local != nil && r.Local.Has(call.Capability) {
		return r.Local.Call(ctx, call)
	}
	return Result{}, errors.New("MCP capability not found")
}

type BindingConfig struct {
	Capability string `json:"capability"`
	Endpoint   string `json:"endpoint"`
	Tool       string `json:"tool"`
	TokenEnv   string `json:"token_env,omitempty"`
	RiskLevel  uint8  `json:"risk_level,omitempty"`
}

// LoadBindings accepts a JSON array. token_env names a runtime environment
// variable; the credential itself never belongs in configuration or logs.
func LoadBindings(encoded string, getenv func(string) string) (*RemoteClient, []BindingConfig, error) {
	client := NewRemoteClient()
	configs, err := ParseBindings(encoded)
	if err != nil {
		return nil, nil, err
	}
	if getenv == nil {
		getenv = os.Getenv
	}
	for _, config := range configs {
		httpClient := http.DefaultClient
		if config.TokenEnv != "" {
			token := getenv(config.TokenEnv)
			if token == "" {
				return nil, nil, errors.New("MCP credential environment variable is not set: " + config.TokenEnv)
			}
			httpClient = &http.Client{Transport: bearerTransport{token: token, base: http.DefaultTransport}}
		}
		if err := client.Register(config.Capability, RemoteBinding{Endpoint: config.Endpoint, ToolName: config.Tool, HTTPClient: httpClient}); err != nil {
			return nil, nil, err
		}
	}
	return client, configs, nil
}

func ParseBindings(encoded string) ([]BindingConfig, error) {
	if encoded == "" {
		return nil, nil
	}
	var configs []BindingConfig
	if err := json.Unmarshal([]byte(encoded), &configs); err != nil {
		return nil, err
	}
	return configs, nil
}

type bearerTransport struct {
	token string
	base  http.RoundTripper
}

func (t bearerTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	clone.Header = request.Header.Clone()
	clone.Header.Set("Authorization", "Bearer "+t.token)
	return t.base.RoundTrip(clone)
}

package model

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type Chat interface {
	Complete(context.Context, []Message) (string, error)
}

// OpenAICompatible intentionally depends only on the public chat-completions
// wire format, so it can point at OpenAI or a compatible private gateway.
type OpenAICompatible struct {
	BaseURL    string
	APIKey     string
	Model      string
	HTTPClient *http.Client
}

func (c OpenAICompatible) Complete(ctx context.Context, messages []Message) (string, error) {
	if c.BaseURL == "" || c.Model == "" || c.APIKey == "" {
		return "", errors.New("LLM base URL, model and API key are required")
	}
	payload, err := json.Marshal(map[string]any{"model": c.Model, "messages": messages})
	if err != nil {
		return "", err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.BaseURL, "/")+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	request.Header.Set("Authorization", "Bearer "+c.APIKey)
	request.Header.Set("Content-Type", "application/json")
	client := c.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	response, err := client.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	var envelope struct {
		Choices []struct {
			Message Message `json:"message"`
		} `json:"choices"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(response.Body).Decode(&envelope); err != nil {
		return "", err
	}
	if response.StatusCode/100 != 2 {
		message := response.Status
		if envelope.Error != nil && envelope.Error.Message != "" {
			message = envelope.Error.Message
		}
		return "", fmt.Errorf("LLM request failed: %s", message)
	}
	if len(envelope.Choices) == 0 || strings.TrimSpace(envelope.Choices[0].Message.Content) == "" {
		return "", errors.New("LLM returned no content")
	}
	return envelope.Choices[0].Message.Content, nil
}

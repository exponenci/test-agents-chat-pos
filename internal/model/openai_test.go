package model

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestOpenAICompatibleComplete(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Fatalf("missing authorization")
		}
		return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"role":"assistant","content":"done"}}]}`)), Header: make(http.Header)}, nil
	})}
	answer, err := (OpenAICompatible{BaseURL: "https://model.example/v1", APIKey: "secret", Model: "test", HTTPClient: client}).Complete(context.Background(), []Message{{Role: "user", Content: "work"}})
	if err != nil || answer != "done" {
		t.Fatalf("answer=%q err=%v", answer, err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }

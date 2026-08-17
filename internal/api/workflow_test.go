package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	commonv1 "github.com/sigaziev/agents-chat-pos/gen/go/pos/common/v1"
	workflowv1 "github.com/sigaziev/agents-chat-pos/gen/go/pos/workflow/v1"
	workflowconnect "github.com/sigaziev/agents-chat-pos/gen/go/pos/workflow/v1/workflowv1connect"
	"github.com/sigaziev/agents-chat-pos/internal/capability"
	"github.com/sigaziev/agents-chat-pos/internal/planner"
	"github.com/sigaziev/agents-chat-pos/internal/policy"
	"github.com/sigaziev/agents-chat-pos/internal/workflow"
)

func TestWorkflowService_ConnectRoundTrip(t *testing.T) {
	repository := workflow.NewMemoryRepository()
	registry := capability.NewRegistry()
	if err := registry.Put(capability.Capability{ID: "assistant.respond", Version: "1", Status: capability.StatusAvailable}); err != nil {
		t.Fatal(err)
	}
	coordinator := workflow.NewCoordinator(repository, registry, policy.New(policy.Rule{ID: "allow", ActorPattern: "*", CapabilityPattern: "*", ActionPattern: "*", Effect: policy.Allow, MaxRiskLevel: 4}))
	service := &WorkflowService{Coordinator: coordinator, Repository: repository, Planner: planner.Planner{DefaultActor: "generalist"}}
	mux := http.NewServeMux()
	path, handler := workflowconnect.NewWorkflowCommandServiceHandler(service)
	mux.Handle(path, handler)
	client := workflowconnect.NewWorkflowCommandServiceClient(&http.Client{Transport: directRoundTripper{handler: mux}}, "http://core.test")
	response, err := client.StartRun(context.Background(), connect.NewRequest(&workflowv1.StartRunRequest{WorkspaceId: "workspace", Goal: "say hello", ActorId: "generalist", IdempotencyKey: "once", Conversation: &commonv1.ConversationRef{Provider: "telegram", ProviderAccountId: "chief", ExternalChatId: "7", Mode: "private"}}))
	if err != nil {
		t.Fatal(err)
	}
	if response.Msg.GetRun().GetId() == "" {
		t.Fatal("run id is empty")
	}
	if response.Msg.GetRun().GetConversation().GetProviderAccountId() != "chief" {
		t.Fatalf("conversation=%#v", response.Msg.GetRun().GetConversation())
	}
}

type directRoundTripper struct{ handler http.Handler }

func (r directRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	recorder := httptest.NewRecorder()
	r.handler.ServeHTTP(recorder, request)
	return recorder.Result(), nil
}

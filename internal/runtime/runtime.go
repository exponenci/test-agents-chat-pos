package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"

	"github.com/sigaziev/agents-chat-pos/internal/artifact"
	"github.com/sigaziev/agents-chat-pos/internal/mcp"
	"github.com/sigaziev/agents-chat-pos/internal/persona"
	"github.com/sigaziev/agents-chat-pos/internal/workflow"
)

type Result struct {
	ArtifactIDs   []string
	Output        []byte
	CapabilityGap string
}

type InvocationContext struct {
	Invocation   workflow.InvocationRequest
	Artifacts    artifact.Store
	Capabilities mcp.Client
}

type Actor interface {
	Invoke(context.Context, InvocationContext) (Result, error)
}

type ClassifiedError struct {
	Code          string
	Message       string
	Retryable     bool
	UnknownEffect bool
}

func (e *ClassifiedError) Error() string { return e.Code + ": " + e.Message }

type Runtime struct {
	mu           sync.Mutex
	actors       map[string]Actor
	actorLocks   map[string]*sync.Mutex
	invocations  map[string]workflow.InvocationRequest
	byKey        map[string]string
	queue        chan workflow.InvocationRequest
	artifacts    artifact.Store
	capabilities mcp.Client
	onResult     func(workflow.InvocationResult) error
}

func New(artifacts artifact.Store, capabilities mcp.Client, queueSize int) *Runtime {
	if queueSize < 1 {
		queueSize = 64
	}
	return &Runtime{
		actors: make(map[string]Actor), actorLocks: make(map[string]*sync.Mutex),
		invocations: make(map[string]workflow.InvocationRequest), byKey: make(map[string]string),
		queue: make(chan workflow.InvocationRequest, queueSize), artifacts: artifacts, capabilities: capabilities,
	}
}

func (r *Runtime) RegisterActor(actorID string, actor Actor) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.actors[actorID] = actor
	if r.actorLocks[actorID] == nil {
		r.actorLocks[actorID] = &sync.Mutex{}
	}
}

func (r *Runtime) OnResult(handler func(workflow.InvocationResult) error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.onResult = handler
}

func (r *Runtime) Start(request workflow.InvocationRequest) (string, bool, error) {
	r.mu.Lock()
	if existing, ok := r.byKey[request.ActorID+":"+request.IdempotencyKey]; ok {
		r.mu.Unlock()
		return existing, true, nil
	}
	if _, ok := r.actors[request.ActorID]; !ok {
		r.mu.Unlock()
		return "", false, errors.New("actor not registered")
	}
	r.invocations[request.ID] = request
	r.byKey[request.ActorID+":"+request.IdempotencyKey] = request.ID
	r.mu.Unlock()
	select {
	case r.queue <- request:
		return request.ID, false, nil
	default:
		r.mu.Lock()
		delete(r.invocations, request.ID)
		delete(r.byKey, request.ActorID+":"+request.IdempotencyKey)
		r.mu.Unlock()
		return "", false, errors.New("invocation queue full")
	}
}

func (r *Runtime) RunWorker(ctx context.Context, workerID string) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case request := <-r.queue:
			r.execute(ctx, workerID, request)
		}
	}
}

func (r *Runtime) execute(parent context.Context, workerID string, request workflow.InvocationRequest) {
	r.mu.Lock()
	actor := r.actors[request.ActorID]
	actorLock := r.actorLocks[request.ActorID]
	handler := r.onResult
	r.mu.Unlock()
	actorLock.Lock()
	defer actorLock.Unlock()
	ctx := parent
	var cancel context.CancelFunc
	if !request.Deadline.IsZero() {
		ctx, cancel = context.WithDeadline(parent, request.Deadline)
		defer cancel()
	}
	result, err := actor.Invoke(ctx, InvocationContext{Invocation: request, Artifacts: r.artifacts, Capabilities: r.capabilities})
	completed := workflow.InvocationResult{
		InvocationID: request.ID, RunID: request.RunID, StepID: request.StepID,
		ArtifactIDs: result.ArtifactIDs, Output: result.Output, CapabilityGap: result.CapabilityGap,
	}
	if err != nil {
		var classified *ClassifiedError
		if errors.As(err, &classified) {
			completed.ErrorCode, completed.ErrorMessage = classified.Code, classified.Message
			completed.Retryable, completed.UnknownEffect = classified.Retryable, classified.UnknownEffect
		} else {
			completed.ErrorCode, completed.ErrorMessage = "ACTOR_FAILED", err.Error()
		}
	}
	if handler != nil {
		_ = handler(completed)
	}
}

// CapabilityActor is a minimal specialist actor. Production LLM actors can
// replace it without gaining access to databases, brokers, or credentials.
type CapabilityActor struct{}

func (CapabilityActor) Invoke(ctx context.Context, in InvocationContext) (Result, error) {
	if in.Invocation.Capability == "" {
		return Result{Output: append([]byte(nil), in.Invocation.Input...)}, nil
	}
	if !in.Capabilities.Has(in.Invocation.Capability) {
		return Result{CapabilityGap: in.Invocation.Capability}, nil
	}
	arguments := capabilityArguments(in.Invocation)
	if in.Invocation.Capability == "message.send" {
		for index := len(in.Invocation.ArtifactIDs) - 1; index >= 0; index-- {
			_, content, getErr := in.Artifacts.Get(in.Invocation.WorkspaceID, in.Invocation.ArtifactIDs[index])
			if getErr != nil {
				continue
			}
			var source map[string]any
			if json.Unmarshal(content, &source) == nil {
				if message, ok := source["message"].(string); ok && message != "" {
					var values map[string]any
					_ = json.Unmarshal(arguments, &values)
					values["message"] = message
					arguments, _ = json.Marshal(values)
					break
				}
			}
		}
	}
	result, err := in.Capabilities.Call(ctx, mcp.Call{
		Capability: in.Invocation.Capability, Tool: in.Invocation.Capability,
		Arguments: arguments, IdempotencyKey: in.Invocation.IdempotencyKey,
	})
	if err != nil {
		return Result{}, err
	}
	artifact, err := in.Artifacts.Put(in.Invocation.WorkspaceID, in.Invocation.RunID, in.Invocation.StepID,
		in.Invocation.ActorID, "actor.result", "application/json", result.Content)
	if err != nil {
		return Result{}, err
	}
	return Result{ArtifactIDs: []string{artifact.ID}, Output: result.Content}, nil
}

func capabilityArguments(invocation workflow.InvocationRequest) []byte {
	values := map[string]any{}
	if len(invocation.Input) > 0 {
		_ = json.Unmarshal(invocation.Input, &values)
	}
	values["workspace_id"] = invocation.WorkspaceID
	values["run_id"] = invocation.RunID
	values["step_id"] = invocation.StepID
	values["actor_id"] = invocation.ActorID
	encoded, err := json.Marshal(values)
	if err != nil {
		return invocation.Input
	}
	return encoded
}

// PersonaActor retains the capability sandbox while attributing user-facing
// output to a durable persona specification.
type PersonaActor struct{ Spec persona.Spec }

func (a PersonaActor) Invoke(ctx context.Context, in InvocationContext) (Result, error) {
	result, err := (CapabilityActor{}).Invoke(ctx, in)
	if err != nil || result.CapabilityGap != "" {
		return result, err
	}
	if in.Invocation.Capability != "assistant.respond" {
		return result, nil
	}
	objective := string(in.Invocation.Input)
	task := ""
	var input map[string]any
	if json.Unmarshal(in.Invocation.Input, &input) == nil {
		for _, key := range []string{"objective", "goal", "task"} {
			if value, ok := input[key].(string); ok && value != "" {
				objective = value
				break
			}
		}
		if value, ok := input["task"].(string); ok {
			task = value
		}
	}
	message := ""
	if strings.Contains(strings.ToLower(task), "synthes") {
		var opinions []string
		for _, artifactID := range in.Invocation.ArtifactIDs {
			_, content, getErr := in.Artifacts.Get(in.Invocation.WorkspaceID, artifactID)
			if getErr != nil {
				continue
			}
			var opinion map[string]any
			if json.Unmarshal(content, &opinion) == nil {
				if text, ok := opinion["message"].(string); ok && text != "" {
					opinions = append(opinions, text)
				}
			}
		}
		message = a.Spec.Name + " — синтез мнений"
		if len(opinions) > 0 {
			message += ":\n- " + strings.Join(opinions, "\n- ")
		}
	} else {
		message = a.Spec.Name + " — независимое мнение с позиции «" + a.Spec.Role + "»"
		if objective != "" {
			message += " по задаче: " + objective
		}
	}
	wrapped, _ := json.Marshal(map[string]any{"actor_id": in.Invocation.ActorID, "name": a.Spec.Name, "role": a.Spec.Role, "message": message, "capability_output": json.RawMessage(result.Output)})
	artifact, storeErr := in.Artifacts.Put(in.Invocation.WorkspaceID, in.Invocation.RunID, in.Invocation.StepID, in.Invocation.ActorID, "actor.opinion", "application/json", wrapped)
	if storeErr != nil {
		return Result{}, storeErr
	}
	result.ArtifactIDs = []string{artifact.ID}
	result.Output = wrapped
	return result, nil
}

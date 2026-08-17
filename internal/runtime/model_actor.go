package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/sigaziev/agents-chat-pos/internal/memory"
	"github.com/sigaziev/agents-chat-pos/internal/model"
	"github.com/sigaziev/agents-chat-pos/internal/persona"
)

type PersonaMemory interface {
	Search(context.Context, string, string, []memory.Kind, int, time.Time) ([]memory.Record, error)
	Put(context.Context, memory.Record) (memory.Record, error)
}

type ModelPersonaActor struct {
	Spec       persona.Spec
	Model      model.Chat
	Memory     PersonaMemory
	MaxContext int
}

func (a ModelPersonaActor) Invoke(ctx context.Context, in InvocationContext) (Result, error) {
	if in.Invocation.Capability != "assistant.respond" {
		return (CapabilityActor{}).Invoke(ctx, in)
	}
	query := objective(in.Invocation.Input)
	memories := ""
	if a.Memory != nil {
		records, err := a.Memory.Search(ctx, in.Invocation.WorkspaceID, query, nil, 50, time.Now().UTC())
		if err != nil {
			return Result{}, err
		}
		var selected []string
		for _, record := range records {
			visibility := record.Attributes["visibility"]
			actorID := record.Attributes["actor_id"]
			if visibility == "shared" || actorID == "" || actorID == in.Invocation.ActorID {
				selected = append(selected, record.Subject+": "+record.Content)
			}
			if len(selected) == 12 {
				break
			}
		}
		memories = strings.Join(selected, "\n")
	}
	var artifacts []string
	for _, artifactID := range in.Invocation.ArtifactIDs {
		_, content, err := in.Artifacts.Get(in.Invocation.WorkspaceID, artifactID)
		if err == nil {
			artifacts = append(artifacts, string(content))
		}
	}
	prompt := BuildPrompt(PromptInput{
		PlatformRules: "Act only within assigned capabilities. Never claim an external action succeeded unless a tool result proves it. Preserve uncertainty and user autonomy.",
		AgentSpec:     fmt.Sprintf("Name: %s\nRole: %s\nTone: %s\nInstructions: %s", a.Spec.Name, a.Spec.Role, a.Spec.Tone, a.Spec.Instructions),
		Policy:        "Use only capabilities supplied by the runtime. High-impact actions require explicit approval.",
		CurrentRun:    fmt.Sprintf("run=%s step=%s", in.Invocation.RunID, in.Invocation.StepID),
		Memories:      memories,
		Artifacts:     strings.Join(artifacts, "\n"),
		UserInput:     query,
	}, a.MaxContext)
	var system []string
	var user string
	for _, section := range prompt.Sections {
		if section.Name == "user_input" {
			user = section.Content
		} else {
			system = append(system, "["+section.Name+"]\n"+section.Content)
		}
	}
	answer, err := a.Model.Complete(ctx, []model.Message{{Role: "system", Content: strings.Join(system, "\n\n")}, {Role: "user", Content: user}})
	if err != nil {
		return Result{}, &ClassifiedError{Code: "MODEL_FAILED", Message: err.Error(), Retryable: true}
	}
	encoded, err := json.Marshal(map[string]any{"actor_id": in.Invocation.ActorID, "name": a.Spec.Name, "role": a.Spec.Role, "message": answer})
	if err != nil {
		return Result{}, err
	}
	stored, err := in.Artifacts.Put(in.Invocation.WorkspaceID, in.Invocation.RunID, in.Invocation.StepID, in.Invocation.ActorID, "actor.response", "application/json", encoded)
	if err != nil {
		return Result{}, err
	}
	if a.Memory != nil {
		attributes := map[string]string{"actor_id": in.Invocation.ActorID, "visibility": "private", "run_id": in.Invocation.RunID}
		_, _ = a.Memory.Put(context.WithoutCancel(ctx), memory.Record{WorkspaceID: in.Invocation.WorkspaceID, Kind: memory.Episodic, Subject: "Conversation with " + a.Spec.Name, Content: "User: " + query + "\nAssistant: " + answer, Confidence: 1, Provenance: []memory.Provenance{{SourceType: "run", SourceID: in.Invocation.RunID}}, Attributes: attributes})
	}
	return Result{ArtifactIDs: []string{stored.ID}, Output: encoded}, nil
}

func objective(input []byte) string {
	var values map[string]any
	if json.Unmarshal(input, &values) == nil {
		for _, key := range []string{"objective", "goal", "task"} {
			if value, ok := values[key].(string); ok && value != "" {
				return value
			}
		}
	}
	return string(input)
}

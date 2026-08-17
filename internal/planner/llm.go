package planner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/sigaziev/agents-chat-pos/internal/id"
	"github.com/sigaziev/agents-chat-pos/internal/workflow"
)

type Model interface {
	Complete(context.Context, ModelRequest) ([]byte, error)
}
type ModelRequest struct {
	System         string
	Input          any
	ResponseSchema json.RawMessage
}
type LLMPlanner struct{ Model Model }
type planningInput struct {
	WorkspaceID, Goal, PolicySummary                      string
	AvailableActorIDs, CapabilityIDs, RelevantArtifactIDs []string
}
type plannedResponse struct {
	Steps []struct {
		ID, Name, Type, ActorID, RequiredCapability string
		DependencyIDs                               []string
		Input                                       json.RawMessage
		MaxAttempts                                 uint32
		TimeoutSeconds                              int64
		RiskLevel                                   uint8
		Pivot                                       bool
	} `json:"steps"`
}

func (p LLMPlanner) CreatePlan(ctx context.Context, workspaceID, goal string, actorIDs, capabilityIDs, artifactIDs []string, policySummary string) (workflow.Plan, error) {
	if p.Model == nil {
		return workflow.Plan{}, errors.New("planner model is not configured")
	}
	schema := json.RawMessage(`{"type":"object","additionalProperties":false,"required":["steps"],"properties":{"steps":{"type":"array","minItems":1,"items":{"type":"object","required":["name","type","actor_id"],"properties":{"id":{"type":"string"},"name":{"type":"string"},"type":{"type":"string"},"actor_id":{"type":"string"},"required_capability":{"type":"string"},"dependency_ids":{"type":"array","items":{"type":"string"}},"input":{},"max_attempts":{"type":"integer","minimum":1},"timeout_seconds":{"type":"integer","minimum":1},"risk_level":{"type":"integer","minimum":0,"maximum":4},"pivot":{"type":"boolean"}}}}}}`)
	raw, err := p.Model.Complete(ctx, ModelRequest{System: "Create a minimal acyclic execution plan. Use only supplied actors and capabilities. Return data matching the schema; do not authorize actions.", Input: planningInput{workspaceID, goal, policySummary, actorIDs, capabilityIDs, artifactIDs}, ResponseSchema: schema})
	if err != nil {
		return workflow.Plan{}, err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var response plannedResponse
	if err := decoder.Decode(&response); err != nil {
		return workflow.Plan{}, err
	}
	plan := workflow.Plan{Version: 1}
	actors := make(map[string]bool, len(actorIDs))
	for _, actorID := range actorIDs {
		actors[actorID] = true
	}
	capabilities := make(map[string]bool, len(capabilityIDs))
	for _, capabilityID := range capabilityIDs {
		capabilities[capabilityID] = true
	}
	for _, candidate := range response.Steps {
		if !actors[candidate.ActorID] {
			return workflow.Plan{}, errors.New("plan references unavailable actor")
		}
		if candidate.RequiredCapability != "" && !capabilities[candidate.RequiredCapability] {
			return workflow.Plan{}, errors.New("plan references unavailable capability")
		}
		stepID := candidate.ID
		if stepID == "" {
			stepID = id.New()
		}
		retry := workflow.DefaultRetryPolicy()
		if candidate.MaxAttempts > 0 {
			retry.MaxAttempts = candidate.MaxAttempts
		}
		timeout := time.Duration(candidate.TimeoutSeconds) * time.Second
		if timeout <= 0 {
			timeout = 5 * time.Minute
		}
		plan.Steps = append(plan.Steps, workflow.PlannedStep{ID: stepID, Name: candidate.Name, Type: candidate.Type, DependencyIDs: candidate.DependencyIDs, ActorID: candidate.ActorID, RequiredCapability: candidate.RequiredCapability, Input: candidate.Input, Retry: retry, Timeout: timeout, RiskLevel: candidate.RiskLevel, Pivot: candidate.Pivot})
	}
	if err := workflow.ValidatePlan(plan); err != nil {
		return workflow.Plan{}, err
	}
	return plan, nil
}

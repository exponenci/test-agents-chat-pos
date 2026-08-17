package planner

import (
	"strings"
	"time"

	"github.com/sigaziev/agents-chat-pos/internal/id"
	"github.com/sigaziev/agents-chat-pos/internal/workflow"
)

// Planner is deliberately replaceable. Rules provide a deterministic local
// baseline until the user configures an LLM-backed planner.
type Planner struct{ DefaultActor string }

func (p Planner) CreatePlan(goal string) workflow.Plan {
	actor := p.DefaultActor
	if actor == "" {
		actor = "generalist"
	}
	lower := strings.ToLower(goal)
	if strings.Contains(lower, "утрен") || strings.Contains(lower, "morning routine") {
		load, checklist, deliver := id.New(), id.New(), id.New()
		return workflow.Plan{Version: 1, Steps: []workflow.PlannedStep{
			{ID: load, Name: "load_today_context", Type: "context.load", ActorID: actor, RequiredCapability: "workspace.context.read", RiskLevel: 0},
			{ID: checklist, Name: "generate_checklist", Type: "routine.checklist.generate", DependencyIDs: []string{load}, ActorID: actor, RequiredCapability: "routine.checklist.generate", RiskLevel: 1},
			{ID: deliver, Name: "deliver_checklist", Type: "message.send", DependencyIDs: []string{checklist}, ActorID: actor, RequiredCapability: "message.send", RiskLevel: 2},
		}}
	}
	if strings.Contains(lower, "рын") || strings.Contains(lower, "market") || strings.Contains(lower, "mvp") {
		research, requirements, architecture, backend, test, deploy := id.New(), id.New(), id.New(), id.New(), id.New(), id.New()
		return workflow.Plan{Version: 1, Steps: []workflow.PlannedStep{
			{ID: research, Name: "market_research", Type: "research", ActorID: actor, RequiredCapability: "research.search", RiskLevel: 0},
			{ID: requirements, Name: "requirements", Type: "document.requirements", DependencyIDs: []string{research}, ActorID: actor, RequiredCapability: "document.write", RiskLevel: 1},
			{ID: architecture, Name: "architecture", Type: "document.architecture", DependencyIDs: []string{requirements}, ActorID: actor, RequiredCapability: "document.write", RiskLevel: 1},
			{ID: backend, Name: "implementation", Type: "code.implement", DependencyIDs: []string{architecture}, ActorID: actor, RequiredCapability: "code.write", RiskLevel: 2, Timeout: 30 * time.Minute},
			{ID: test, Name: "test", Type: "code.test", DependencyIDs: []string{backend}, ActorID: actor, RequiredCapability: "code.test", RiskLevel: 2},
			{ID: deploy, Name: "deploy", Type: "production.deploy", DependencyIDs: []string{test}, ActorID: actor, RequiredCapability: "production.deploy", RiskLevel: 4, Pivot: true},
		}}
	}
	stepID := id.New()
	return workflow.Plan{Version: 1, Steps: []workflow.PlannedStep{{
		ID: stepID, Name: "fulfill_goal", Type: "goal.fulfill", ActorID: actor,
		RequiredCapability: "assistant.respond", RiskLevel: 1,
	}}}
}

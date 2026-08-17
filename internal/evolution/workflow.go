package evolution

import (
	"errors"

	"github.com/sigaziev/agents-chat-pos/internal/capability"
	"github.com/sigaziev/agents-chat-pos/internal/id"
	"github.com/sigaziev/agents-chat-pos/internal/workflow"
)

type Manager struct {
	Coordinator *workflow.Coordinator
	Registry    *capability.Registry
	Repository  workflow.Repository
	ActorID     string
}

func (m Manager) StartForGap(workspaceID, originalRunID, capabilityID string) (string, error) {
	if m.Coordinator == nil || m.Registry == nil || m.Repository == nil {
		return "", errors.New("evolution manager is not configured")
	}
	actorID := m.ActorID
	if actorID == "" {
		actorID = "capability-developer"
	}
	run, _, err := m.Coordinator.StartRun(workspaceID, "Develop capability "+capabilityID, actorID, "capability-gap:"+originalRunID+":"+capabilityID, DevelopmentPlan(actorID, capabilityID))
	if err != nil {
		return "", err
	}
	if err := m.Coordinator.LinkBlockedRun(workspaceID, originalRunID, run.ID); err != nil {
		return "", err
	}
	return run.ID, nil
}
func (m Manager) ActivateAndResume(workspaceID, originalRunID string, registered capability.Capability) error {
	if registered.Status != capability.StatusAvailable {
		return errors.New("capability health check has not passed")
	}
	if err := m.Registry.Put(registered); err != nil {
		return err
	}
	return m.Coordinator.ResumeRun(workspaceID, originalRunID)
}

// DevelopmentPlan turns a capability gap into an isolated, approval-gated
// workflow. Generated code remains an artifact until the deployment step.
func DevelopmentPlan(actorID, capabilityID string) workflow.Plan {
	search, evaluate, generate, build, integration, security, candidate, approval, deploy, health := id.New(), id.New(), id.New(), id.New(), id.New(), id.New(), id.New(), id.New(), id.New(), id.New()
	return workflow.Plan{Version: 1, Steps: []workflow.PlannedStep{
		{ID: search, Name: "search_existing_capability", Type: "capability.search", ActorID: actorID, RequiredCapability: "capability.catalog.read", RiskLevel: 0, Input: []byte(capabilityID)},
		{ID: evaluate, Name: "evaluate_existing_mcp", Type: "mcp.evaluate", DependencyIDs: []string{search}, ActorID: actorID, RequiredCapability: "mcp.inspect", RiskLevel: 0},
		{ID: generate, Name: "generate_adapter", Type: "code.generate", DependencyIDs: []string{evaluate}, ActorID: actorID, RequiredCapability: "code.write", RiskLevel: 2},
		{ID: build, Name: "build_in_sandbox", Type: "sandbox.build", DependencyIDs: []string{generate}, ActorID: actorID, RequiredCapability: "sandbox.build", RiskLevel: 2},
		{ID: integration, Name: "integration_test", Type: "sandbox.test", DependencyIDs: []string{build}, ActorID: actorID, RequiredCapability: "sandbox.test", RiskLevel: 2},
		{ID: security, Name: "security_test", Type: "security.scan", DependencyIDs: []string{integration}, ActorID: actorID, RequiredCapability: "security.scan", RiskLevel: 2},
		{ID: candidate, Name: "register_candidate", Type: "capability.candidate.register", DependencyIDs: []string{security}, ActorID: actorID, RequiredCapability: "capability.registry.write", RiskLevel: 2},
		{ID: approval, Name: "approve_deployment", Type: "deployment.approve", DependencyIDs: []string{candidate}, ActorID: actorID, RequiredCapability: "approval.request", RiskLevel: 4},
		{ID: deploy, Name: "deploy", Type: "capability.deploy", DependencyIDs: []string{approval}, ActorID: actorID, RequiredCapability: "deployment.control", RiskLevel: 4, Pivot: true},
		{ID: health, Name: "capability_healthcheck", Type: "capability.health", DependencyIDs: []string{deploy}, ActorID: actorID, RequiredCapability: "capability.health", RiskLevel: 0},
	}}
}

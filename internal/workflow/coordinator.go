package workflow

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/sigaziev/agents-chat-pos/internal/capability"
	"github.com/sigaziev/agents-chat-pos/internal/id"
	"github.com/sigaziev/agents-chat-pos/internal/policy"
)

type Coordinator struct {
	mu           sync.Mutex
	repository   Repository
	capabilities *capability.Registry
	policy       *policy.Engine
	starter      InvocationStarter
	now          func() time.Time
	approvals    interface {
		Issue(workspaceID, runID, stepID, actorID, toolName, argsHash string, risk uint8) (string, error)
		Consume(token, actorID, toolName, argsHash string, risk uint8) error
	}
	approvalNotifier func(workspaceID, runID, stepID, token, argsHash string)
	notifier         func(Notification)
}

func NewCoordinator(repository Repository, capabilities *capability.Registry, policyEngine *policy.Engine) *Coordinator {
	return &Coordinator{repository: repository, capabilities: capabilities, policy: policyEngine, now: time.Now}
}

func (c *Coordinator) SetInvocationStarter(starter InvocationStarter) { c.starter = starter }
func (c *Coordinator) SetApprovalAuthorizer(authorizer interface {
	Issue(workspaceID, runID, stepID, actorID, toolName, argsHash string, risk uint8) (string, error)
	Consume(token, actorID, toolName, argsHash string, risk uint8) error
}) {
	c.approvals = authorizer
}
func (c *Coordinator) SetApprovalNotifier(notifier func(workspaceID, runID, stepID, token, argsHash string)) {
	c.approvalNotifier = notifier
}
func (c *Coordinator) SetNotifier(notifier func(Notification)) { c.notifier = notifier }

func (c *Coordinator) StartRun(workspaceID, goal, createdBy, idempotencyKey string, plan Plan) (*Run, bool, error) {
	return c.StartRunWithOptions(workspaceID, goal, createdBy, idempotencyKey, plan, StartOptions{})
}

func (c *Coordinator) StartRunWithOptions(workspaceID, goal, createdBy, idempotencyKey string, plan Plan, options StartOptions) (*Run, bool, error) {
	if workspaceID == "" || goal == "" || createdBy == "" || idempotencyKey == "" {
		return nil, false, errors.New("workspace, goal, creator and idempotency key are required")
	}
	if err := ValidatePlan(plan); err != nil {
		return nil, false, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now().UTC()
	runID := id.New()
	run := &Run{
		ID: runID, WorkspaceID: workspaceID, Goal: goal, Status: RunRunning,
		PlanVersion: max(plan.Version, 1), Steps: make(map[string]*Step), CreatedBy: createdBy,
		IdempotencyKey: idempotencyKey, Version: 1, CreatedAt: now, UpdatedAt: now,
		Metadata: ensureMap(options.Metadata), Conversation: options.Conversation,
	}
	for _, planned := range plan.Steps {
		retry := planned.Retry
		if retry.MaxAttempts == 0 {
			retry = DefaultRetryPolicy()
		}
		timeout := planned.Timeout
		if timeout <= 0 {
			timeout = 5 * time.Minute
		}
		run.Steps[planned.ID] = &Step{
			ID: planned.ID, RunID: runID, Name: planned.Name, Type: planned.Type,
			DependencyIDs: append([]string(nil), planned.DependencyIDs...), ActorID: planned.ActorID,
			RequiredCapability: planned.RequiredCapability, Status: StepPending,
			Input: append([]byte(nil), planned.Input...), Retry: retry, Timeout: timeout,
			RiskLevel: planned.RiskLevel, Pivot: planned.Pivot, Version: 1,
		}
	}
	created, duplicate, err := c.repository.Create(run)
	if err != nil || duplicate {
		return created, duplicate, err
	}
	if err := c.progress(created); err != nil {
		return nil, false, err
	}
	updated, err := c.repository.Get(workspaceID, runID)
	if err == nil && (updated.Status == RunBlocked || updated.Status == RunFailed) {
		notification := Notification{Run: updated}
		if updated.Status == RunBlocked {
			notification.Kind, notification.ErrorCode, notification.ErrorMessage = NotificationRunBlocked, "CAPABILITY_NOT_FOUND", updated.Metadata["capability_gap"]
		} else {
			notification.Kind, notification.ErrorCode, notification.ErrorMessage = NotificationRunFailed, "POLICY_DENIED", "policy denied the planned action"
		}
		for _, step := range updated.Steps {
			if step.Status == StepBlocked || step.Status == StepFailed {
				notification.StepID, notification.ActorID = step.ID, step.ActorID
				break
			}
		}
		c.emit(notification)
	}
	return updated, false, err
}

func (c *Coordinator) progress(run *Run) error {
	if run.Status != RunRunning {
		return nil
	}
	expected := run.Version
	changed := false
	allSucceeded := true
	for _, step := range run.Steps {
		if step.Status != StepSucceeded && step.Status != StepCompensated {
			allSucceeded = false
		}
		if step.Status != StepPending && step.Status != StepReady {
			continue
		}
		if !dependenciesSucceeded(run, step) {
			continue
		}
		if step.RequiredCapability != "" {
			registered, ok := c.capabilities.Get(step.RequiredCapability)
			if !ok {
				step.Status = StepBlocked
				run.Status = RunBlocked
				run.Metadata = ensureMap(run.Metadata)
				run.Metadata["capability_gap"] = step.RequiredCapability
				changed = true
				continue
			}
			if registered.RiskLevel > step.RiskLevel {
				step.RiskLevel = registered.RiskLevel
			}
		}
		decision := c.policy.Evaluate(policy.Facts{
			ActorID: step.ActorID, Capability: step.RequiredCapability,
			Action: step.Type, RiskLevel: step.RiskLevel,
		})
		switch decision.Effect {
		case policy.Deny:
			step.Status = StepFailed
			run.Status = RunFailed
			changed = true
			continue
		case policy.RequireApproval:
			if step.ApprovedArgsHash == "" {
				if c.approvals == nil {
					step.Status = StepFailed
					run.Status = RunFailed
					changed = true
					continue
				}
				digest := sha256.Sum256(step.Input)
				argsHash := hex.EncodeToString(digest[:])
				token, err := c.approvals.Issue(run.WorkspaceID, run.ID, step.ID, step.ActorID, step.RequiredCapability, argsHash, step.RiskLevel)
				if err != nil {
					return err
				}
				if c.approvalNotifier != nil {
					go c.approvalNotifier(run.WorkspaceID, run.ID, step.ID, token, argsHash)
				}
				step.Status = StepWaitingApproval
				run.Status = RunWaiting
				changed = true
				continue
			}
		}
		if c.starter == nil {
			step.Status = StepReady
			changed = true
			continue
		}
		attemptNumber := uint32(len(step.Attempts) + 1)
		attempt := &StepAttempt{
			ID: id.New(), AttemptNumber: attemptNumber, Status: "running",
			IdempotencyKey: fmt.Sprintf("%s:%s:%d", run.ID, step.ID, attemptNumber), StartedAt: c.now().UTC(),
		}
		invocationID := id.New()
		step.Attempts = append(step.Attempts, attempt)
		step.Status = StepRunning
		step.Version++
		changed = true
		run.Version++
		run.UpdatedAt = c.now().UTC()
		if err := c.repository.Update(run, expected); err != nil {
			return err
		}
		expected = run.Version
		artifacts := dependencyArtifacts(run, step)
		deadline := c.now().Add(step.Timeout)
		if !run.Deadline.IsZero() && run.Deadline.Before(deadline) {
			deadline = run.Deadline
		}
		actualID, _, err := c.starter.Start(InvocationRequest{
			ID: invocationID, WorkspaceID: run.WorkspaceID, ActorID: step.ActorID, RunID: run.ID,
			StepID: step.ID, Capability: step.RequiredCapability, Input: step.Input,
			ArtifactIDs: artifacts, IdempotencyKey: attempt.IdempotencyKey, Deadline: deadline,
		})
		if err != nil {
			attempt.Status, attempt.ErrorCode, attempt.ErrorMessage = "failed", "INVOCATION_REJECTED", err.Error()
			attempt.FinishedAt = c.now().UTC()
			step.Status = StepFailed
			run.Status = RunFailed
		} else {
			attempt.InvocationID = actualID
		}
	}
	if allSucceeded {
		run.Status = RunSucceeded
		changed = true
	}
	if changed {
		run.Version++
		run.UpdatedAt = c.now().UTC()
		return c.repository.Update(run, expected)
	}
	return nil
}

func (c *Coordinator) HandleInvocationResult(result InvocationResult) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	runs, err := c.repository.ListActive()
	if err != nil {
		return err
	}
	var run *Run
	for _, candidate := range runs {
		if candidate.ID == result.RunID {
			run = candidate
			break
		}
	}
	if run == nil {
		return ErrRunNotFound
	}
	step, ok := run.Steps[result.StepID]
	if !ok {
		return errors.New("step not found")
	}
	if step.Status != StepRunning {
		return nil
	}
	expected := run.Version
	attempt := latestAttempt(step)
	if attempt == nil || attempt.InvocationID != result.InvocationID {
		return nil
	}
	attempt.FinishedAt = c.now().UTC()
	if result.ErrorCode == "" && result.CapabilityGap == "" {
		attempt.Status = "succeeded"
		step.Status = StepSucceeded
		step.OutputArtifactIDs = append([]string(nil), result.ArtifactIDs...)
	} else if result.CapabilityGap != "" {
		attempt.Status, attempt.ErrorCode, attempt.ErrorMessage = "failed", "CAPABILITY_NOT_FOUND", result.CapabilityGap
		step.Status, run.Status = StepBlocked, RunBlocked
		run.Metadata = ensureMap(run.Metadata)
		run.Metadata["capability_gap"] = result.CapabilityGap
	} else if result.UnknownEffect {
		attempt.Status, attempt.ErrorCode, attempt.ErrorMessage = "unknown_external_state", result.ErrorCode, result.ErrorMessage
		step.Status, run.Status = StepBlocked, RunBlocked
	} else if result.Retryable && uint32(len(step.Attempts)) < step.Retry.MaxAttempts &&
		(run.Deadline.IsZero() || c.now().Before(run.Deadline)) {
		attempt.Status, attempt.ErrorCode, attempt.ErrorMessage = "failed_retryable", result.ErrorCode, result.ErrorMessage
		step.Status = StepPending
	} else {
		attempt.Status, attempt.ErrorCode, attempt.ErrorMessage = "failed_final", result.ErrorCode, result.ErrorMessage
		step.Status, run.Status = StepFailed, RunFailed
	}
	step.Version++
	run.Version++
	run.UpdatedAt = c.now().UTC()
	if err := c.repository.Update(run, expected); err != nil {
		return err
	}
	progressErr := c.progress(run)
	if progressErr != nil {
		return progressErr
	}
	current, err := c.repository.Get(run.WorkspaceID, run.ID)
	if err != nil {
		return err
	}
	notification := Notification{Run: current, StepID: step.ID, ActorID: step.ActorID, Output: append([]byte(nil), result.Output...), ErrorCode: attempt.ErrorCode, ErrorMessage: attempt.ErrorMessage, Attempt: attempt.AttemptNumber}
	switch {
	case attempt.Status == "failed_retryable":
		notification.Kind = NotificationRetrying
	case current.Status == RunSucceeded:
		notification.Kind = NotificationRunSucceeded
	case current.Status == RunFailed:
		notification.Kind = NotificationRunFailed
	case current.Status == RunBlocked:
		notification.Kind = NotificationRunBlocked
	default:
		notification.Kind = NotificationStepSucceeded
	}
	c.emit(notification)
	return nil
}

func (c *Coordinator) ApproveStep(workspaceID, runID, stepID, normalizedArgsHash string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	run, err := c.repository.Get(workspaceID, runID)
	if err != nil {
		return err
	}
	step, ok := run.Steps[stepID]
	if !ok || step.Status != StepWaitingApproval {
		return errors.New("step is not waiting for approval")
	}
	if normalizedArgsHash == "" {
		sum := sha256.Sum256(step.Input)
		normalizedArgsHash = hex.EncodeToString(sum[:])
	}
	expected := run.Version
	step.ApprovedArgsHash = normalizedArgsHash
	step.Status = StepPending
	run.Status = RunRunning
	step.Version++
	run.Version++
	run.UpdatedAt = c.now().UTC()
	if err := c.repository.Update(run, expected); err != nil {
		return err
	}
	return c.progress(run)
}

func (c *Coordinator) ApproveStepWithToken(workspaceID, runID, stepID, token string) error {
	c.mu.Lock()
	run, err := c.repository.Get(workspaceID, runID)
	if err != nil {
		c.mu.Unlock()
		return err
	}
	step, ok := run.Steps[stepID]
	if !ok || step.Status != StepWaitingApproval {
		c.mu.Unlock()
		return errors.New("step is not waiting for approval")
	}
	digest := sha256.Sum256(step.Input)
	argsHash := hex.EncodeToString(digest[:])
	authorizer := c.approvals
	if authorizer == nil {
		c.mu.Unlock()
		return errors.New("approval authorizer not configured")
	}
	if err := authorizer.Consume(token, step.ActorID, step.RequiredCapability, argsHash, step.RiskLevel); err != nil {
		c.mu.Unlock()
		return err
	}
	expected := run.Version
	step.ApprovedArgsHash = argsHash
	step.Status = StepPending
	run.Status = RunRunning
	step.Version++
	run.Version++
	run.UpdatedAt = c.now().UTC()
	if err := c.repository.Update(run, expected); err != nil {
		c.mu.Unlock()
		return err
	}
	err = c.progress(run)
	c.mu.Unlock()
	return err
}

func (c *Coordinator) Recover() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	runs, err := c.repository.ListActive()
	if err != nil {
		return err
	}
	for _, run := range runs {
		expected := run.Version
		changed := false
		for _, step := range run.Steps {
			if step.Status == StepRunning {
				step.Status = StepPending
				changed = true
			}
		}
		if changed {
			run.Version++
			run.UpdatedAt = c.now().UTC()
			if err := c.repository.Update(run, expected); err != nil {
				return err
			}
		}
		if run.Status == RunRunning {
			if err := c.progress(run); err != nil {
				return err
			}
		}
	}
	return nil
}

// RecoverDurable leaves running steps attached to their durable invocation;
// the invocation lease, not a core-process restart, decides when work is safe
// to reclaim. Pending steps are progressed normally.
func (c *Coordinator) RecoverDurable() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	runs, err := c.repository.ListActive()
	if err != nil {
		return err
	}
	for _, run := range runs {
		if run.Status == RunRunning {
			if err := c.progress(run); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *Coordinator) CancelRun(workspaceID, runID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	run, err := c.repository.Get(workspaceID, runID)
	if err != nil {
		return err
	}
	if run.Status == RunSucceeded || run.Status == RunFailed || run.Status == RunCanceled {
		return nil
	}
	expected := run.Version
	run.Status = RunCanceling
	for _, step := range run.Steps {
		switch step.Status {
		case StepPending, StepReady, StepRunning, StepWaitingApproval, StepBlocked:
			step.Status = StepCanceled
			step.Version++
		}
	}
	run.Status = RunCanceled
	run.Version++
	run.UpdatedAt = c.now().UTC()
	err = c.repository.Update(run, expected)
	if err == nil {
		c.emit(Notification{Kind: NotificationRunCanceled, Run: cloneRun(run)})
	}
	return err
}

func (c *Coordinator) ResumeRun(workspaceID, runID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	run, err := c.repository.Get(workspaceID, runID)
	if err != nil {
		return err
	}
	if run.Status != RunBlocked {
		return errors.New("run is not blocked")
	}
	expected := run.Version
	for _, step := range run.Steps {
		if step.Status != StepBlocked {
			continue
		}
		if step.RequiredCapability != "" {
			if _, ok := c.capabilities.Get(step.RequiredCapability); !ok {
				return capability.ErrUnavailable
			}
		}
		step.Status = StepPending
		step.Version++
	}
	run.Status = RunRunning
	delete(run.Metadata, "capability_gap")
	run.Version++
	run.UpdatedAt = c.now().UTC()
	if err := c.repository.Update(run, expected); err != nil {
		return err
	}
	return c.progress(run)
}

func (c *Coordinator) ApplyPlanPatch(workspaceID, runID string, patch PlanPatch) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	run, err := c.repository.Get(workspaceID, runID)
	if err != nil {
		return err
	}
	if err := ValidatePatch(run, patch); err != nil {
		return err
	}
	expected := run.Version
	for _, stepID := range patch.CancelPendingStepIDs {
		step := run.Steps[stepID]
		step.Status = StepCanceled
		step.Version++
	}
	for _, planned := range patch.AddSteps {
		retry := planned.Retry
		if retry.MaxAttempts == 0 {
			retry = DefaultRetryPolicy()
		}
		timeout := planned.Timeout
		if timeout <= 0 {
			timeout = 5 * time.Minute
		}
		run.Steps[planned.ID] = &Step{ID: planned.ID, RunID: run.ID, Name: planned.Name, Type: planned.Type, DependencyIDs: append([]string(nil), planned.DependencyIDs...), ActorID: planned.ActorID, RequiredCapability: planned.RequiredCapability, Status: StepPending, Input: append([]byte(nil), planned.Input...), Retry: retry, Timeout: timeout, RiskLevel: planned.RiskLevel, Pivot: planned.Pivot, Version: 1}
	}
	run.PlanVersion++
	run.Status = RunRunning
	run.Version++
	run.UpdatedAt = c.now().UTC()
	if err := c.repository.Update(run, expected); err != nil {
		return err
	}
	return c.progress(run)
}

func (c *Coordinator) LinkBlockedRun(workspaceID, runID, dependencyRunID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	run, err := c.repository.Get(workspaceID, runID)
	if err != nil {
		return err
	}
	if run.Status != RunBlocked {
		return errors.New("run is not blocked")
	}
	expected := run.Version
	run.BlockedOnRunID = dependencyRunID
	run.Version++
	run.UpdatedAt = c.now().UTC()
	return c.repository.Update(run, expected)
}

func dependenciesSucceeded(run *Run, step *Step) bool {
	for _, id := range step.DependencyIDs {
		dependency, ok := run.Steps[id]
		if !ok || dependency.Status != StepSucceeded {
			return false
		}
	}
	return true
}

func dependencyArtifacts(run *Run, step *Step) []string {
	result := append([]string(nil), step.InputArtifactIDs...)
	for _, dependencyID := range step.DependencyIDs {
		result = append(result, run.Steps[dependencyID].OutputArtifactIDs...)
	}
	return result
}

func latestAttempt(step *Step) *StepAttempt {
	if len(step.Attempts) == 0 {
		return nil
	}
	return step.Attempts[len(step.Attempts)-1]
}
func ensureMap(values map[string]string) map[string]string {
	result := make(map[string]string, len(values))
	for key, value := range values {
		result[key] = value
	}
	return result
}

func (c *Coordinator) emit(notification Notification) {
	if c.notifier == nil || notification.Run == nil || notification.Run.Conversation.ProviderAccountID == "" {
		return
	}
	notification.Run = cloneRun(notification.Run)
	// The notifier must return quickly. Calling it in transition order lets the
	// composition enqueue messages without a synthesis overtaking opinions.
	c.notifier(notification)
}
func max(a, b uint64) uint64 {
	if a > b {
		return a
	}
	return b
}

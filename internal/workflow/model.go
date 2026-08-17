package workflow

import "time"

type RunStatus uint8

const (
	RunPlanning RunStatus = iota + 1
	RunRunning
	RunWaiting
	RunBlocked
	RunSucceeded
	RunFailed
	RunCanceling
	RunCanceled
)

type StepStatus uint8

const (
	StepPending StepStatus = iota + 1
	StepReady
	StepRunning
	StepWaitingApproval
	StepBlocked
	StepSucceeded
	StepFailed
	StepCompensating
	StepCompensated
	StepCanceled
)

type RetryPolicy struct {
	MaxAttempts    uint32        `json:"max_attempts"`
	InitialBackoff time.Duration `json:"initial_backoff"`
	MaxBackoff     time.Duration `json:"max_backoff"`
	Multiplier     float64       `json:"multiplier"`
}

func DefaultRetryPolicy() RetryPolicy {
	return RetryPolicy{MaxAttempts: 3, InitialBackoff: time.Second, MaxBackoff: time.Minute, Multiplier: 2}
}

type Step struct {
	ID                         string         `json:"id"`
	RunID                      string         `json:"run_id"`
	Name                       string         `json:"name"`
	Type                       string         `json:"type"`
	DependencyIDs              []string       `json:"dependency_ids"`
	ActorID                    string         `json:"actor_id"`
	RequiredCapability         string         `json:"required_capability"`
	Status                     StepStatus     `json:"status"`
	Input                      []byte         `json:"input,omitempty"`
	InputArtifactIDs           []string       `json:"input_artifact_ids,omitempty"`
	OutputArtifactIDs          []string       `json:"output_artifact_ids,omitempty"`
	Retry                      RetryPolicy    `json:"retry"`
	Timeout                    time.Duration  `json:"timeout"`
	CompensationStepTemplateID string         `json:"compensation_step_template_id,omitempty"`
	RiskLevel                  uint8          `json:"risk_level"`
	Pivot                      bool           `json:"pivot"`
	Attempts                   []*StepAttempt `json:"attempts,omitempty"`
	ApprovedArgsHash           string         `json:"approved_args_hash,omitempty"`
	Version                    uint64         `json:"version"`
}

type StepAttempt struct {
	ID             string    `json:"id"`
	AttemptNumber  uint32    `json:"attempt_number"`
	InvocationID   string    `json:"invocation_id"`
	WorkerID       string    `json:"worker_id,omitempty"`
	Status         string    `json:"status"`
	IdempotencyKey string    `json:"idempotency_key"`
	StartedAt      time.Time `json:"started_at"`
	FinishedAt     time.Time `json:"finished_at,omitempty"`
	ErrorCode      string    `json:"error_code,omitempty"`
	ErrorMessage   string    `json:"error_message,omitempty"`
}

type Run struct {
	ID             string            `json:"id"`
	WorkspaceID    string            `json:"workspace_id"`
	Goal           string            `json:"goal"`
	Status         RunStatus         `json:"status"`
	PlanVersion    uint64            `json:"plan_version"`
	Steps          map[string]*Step  `json:"steps"`
	CreatedBy      string            `json:"created_by"`
	PolicySetID    string            `json:"policy_set_id,omitempty"`
	IdempotencyKey string            `json:"idempotency_key"`
	BlockedOnRunID string            `json:"blocked_on_run_id,omitempty"`
	Deadline       time.Time         `json:"deadline,omitempty"`
	Version        uint64            `json:"version"`
	CreatedAt      time.Time         `json:"created_at"`
	UpdatedAt      time.Time         `json:"updated_at"`
	Metadata       map[string]string `json:"metadata,omitempty"`
	Conversation   ConversationRef   `json:"conversation,omitempty"`
}

// ConversationRef is the durable reply route for a Run. ProviderAccountID is
// the user-visible bot persona; ExternalThreadID identifies a forum topic.
type ConversationRef struct {
	Provider          string `json:"provider,omitempty"`
	ProviderAccountID string `json:"provider_account_id,omitempty"`
	ExternalUserID    string `json:"external_user_id,omitempty"`
	ExternalChatID    string `json:"external_chat_id,omitempty"`
	ExternalThreadID  string `json:"external_thread_id,omitempty"`
	Mode              string `json:"mode,omitempty"`
}

type StartOptions struct {
	Conversation ConversationRef
	Metadata     map[string]string
}

type NotificationKind string

const (
	NotificationStepSucceeded  NotificationKind = "step_succeeded"
	NotificationRetrying       NotificationKind = "retrying"
	NotificationApprovalNeeded NotificationKind = "approval_needed"
	NotificationRunBlocked     NotificationKind = "run_blocked"
	NotificationRunFailed      NotificationKind = "run_failed"
	NotificationRunSucceeded   NotificationKind = "run_succeeded"
	NotificationRunCanceled    NotificationKind = "run_canceled"
)

type Notification struct {
	Kind          NotificationKind
	Run           *Run
	StepID        string
	ActorID       string
	Output        []byte
	ErrorCode     string
	ErrorMessage  string
	ApprovalToken string
	ArgsHash      string
	Attempt       uint32
}

type PlannedStep struct {
	ID                 string
	Name               string
	Type               string
	DependencyIDs      []string
	ActorID            string
	RequiredCapability string
	Input              []byte
	Retry              RetryPolicy
	Timeout            time.Duration
	RiskLevel          uint8
	Pivot              bool
}

type Plan struct {
	Version uint64
	Steps   []PlannedStep
}

type PlanPatch struct {
	BasedOnVersion       uint64
	AddSteps             []PlannedStep
	CancelPendingStepIDs []string
}

type InvocationResult struct {
	InvocationID  string
	RunID         string
	StepID        string
	ArtifactIDs   []string
	Output        []byte
	ErrorCode     string
	ErrorMessage  string
	Retryable     bool
	UnknownEffect bool
	CapabilityGap string
}

type InvocationRequest struct {
	ID             string
	WorkspaceID    string
	ActorID        string
	RunID          string
	StepID         string
	Capability     string
	Input          []byte
	ArtifactIDs    []string
	IdempotencyKey string
	Deadline       time.Time
}

type InvocationStarter interface {
	Start(InvocationRequest) (invocationID string, duplicate bool, err error)
}

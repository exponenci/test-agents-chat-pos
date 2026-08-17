package workflow

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresRepository struct{ pool *pgxpool.Pool }

func NewPostgresRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{pool: pool}
}

func (r *PostgresRepository) Create(run *Run) (*Run, bool, error) {
	ctx := context.Background()
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	command, err := tx.Exec(ctx, `INSERT INTO runs(id,workspace_id,goal,status,plan_version,created_by,policy_set_id,command_idempotency_key,blocked_on_run_id,deadline,metadata,version,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,NULLIF($7,'')::uuid,$8,NULLIF($9,'')::uuid,$10,$11,$12,$13,$14) ON CONFLICT(workspace_id,command_idempotency_key) DO NOTHING`, run.ID, run.WorkspaceID, run.Goal, run.Status, run.PlanVersion, run.CreatedBy, run.PolicySetID, run.IdempotencyKey, run.BlockedOnRunID, nullTime(run.Deadline), runMetadata(run), run.Version, run.CreatedAt, run.UpdatedAt)
	if err != nil {
		return nil, false, err
	}
	if command.RowsAffected() == 0 {
		var existingID string
		if err := tx.QueryRow(ctx, "SELECT id::text FROM runs WHERE workspace_id=$1 AND command_idempotency_key=$2", run.WorkspaceID, run.IdempotencyKey).Scan(&existingID); err != nil {
			return nil, false, err
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, false, err
		}
		existing, err := r.Get(run.WorkspaceID, existingID)
		return existing, true, err
	}
	for _, step := range run.Steps {
		if err := upsertStep(ctx, tx, step); err != nil {
			return nil, false, err
		}
	}
	for _, step := range run.Steps {
		if err := upsertDelegation(ctx, tx, run, step); err != nil {
			return nil, false, err
		}
	}
	for _, step := range run.Steps {
		for _, dependency := range step.DependencyIDs {
			if _, err := tx.Exec(ctx, "INSERT INTO step_dependencies(step_id,dependency_step_id) VALUES($1,$2) ON CONFLICT DO NOTHING", step.ID, dependency); err != nil {
				return nil, false, err
			}
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, false, err
	}
	return cloneRun(run), false, nil
}

func (r *PostgresRepository) Get(workspaceID, runID string) (*Run, error) {
	ctx := context.Background()
	run := &Run{Steps: make(map[string]*Step)}
	var status int16
	var deadline *time.Time
	err := r.pool.QueryRow(ctx, `SELECT id::text,workspace_id::text,goal,status,plan_version,created_by,COALESCE(policy_set_id::text,''),command_idempotency_key,COALESCE(blocked_on_run_id::text,''),deadline,metadata,version,created_at,updated_at FROM runs WHERE workspace_id=$1 AND id=$2`, workspaceID, runID).Scan(&run.ID, &run.WorkspaceID, &run.Goal, &status, &run.PlanVersion, &run.CreatedBy, &run.PolicySetID, &run.IdempotencyKey, &run.BlockedOnRunID, &deadline, &run.Metadata, &run.Version, &run.CreatedAt, &run.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrRunNotFound
	}
	if err != nil {
		return nil, err
	}
	run.Status = RunStatus(status)
	loadConversation(run)
	if deadline != nil {
		run.Deadline = *deadline
	}
	rows, err := r.pool.Query(ctx, `SELECT id::text,name,type,actor_id,COALESCE(required_capability,''),status,input_proto,input_artifact_ids::text[],output_artifact_ids::text[],max_attempts,EXTRACT(EPOCH FROM initial_backoff)::float8,EXTRACT(EPOCH FROM max_backoff)::float8,backoff_multiplier,EXTRACT(EPOCH FROM timeout)::float8,COALESCE(compensation_step_template_id,''),risk_level,is_pivot,version FROM steps WHERE run_id=$1`, runID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		step := &Step{RunID: runID}
		var stepStatus, risk int16
		var initialSeconds, maxSeconds, timeoutSeconds float64
		if err := rows.Scan(&step.ID, &step.Name, &step.Type, &step.ActorID, &step.RequiredCapability, &stepStatus, &step.Input, &step.InputArtifactIDs, &step.OutputArtifactIDs, &step.Retry.MaxAttempts, &initialSeconds, &maxSeconds, &step.Retry.Multiplier, &timeoutSeconds, &step.CompensationStepTemplateID, &risk, &step.Pivot, &step.Version); err != nil {
			rows.Close()
			return nil, err
		}
		step.Status, step.RiskLevel = StepStatus(stepStatus), uint8(risk)
		step.Retry.InitialBackoff, step.Retry.MaxBackoff, step.Timeout = time.Duration(initialSeconds*float64(time.Second)), time.Duration(maxSeconds*float64(time.Second)), time.Duration(timeoutSeconds*float64(time.Second))
		run.Steps[step.ID] = step
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	dependencies, err := r.pool.Query(ctx, "SELECT step_id::text,dependency_step_id::text FROM step_dependencies WHERE step_id IN (SELECT id FROM steps WHERE run_id=$1)", runID)
	if err != nil {
		return nil, err
	}
	for dependencies.Next() {
		var stepID, dependencyID string
		if err := dependencies.Scan(&stepID, &dependencyID); err != nil {
			dependencies.Close()
			return nil, err
		}
		run.Steps[stepID].DependencyIDs = append(run.Steps[stepID].DependencyIDs, dependencyID)
	}
	dependencies.Close()
	if err := dependencies.Err(); err != nil {
		return nil, err
	}
	attempts, err := r.pool.Query(ctx, `SELECT id::text,step_id::text,attempt_number,COALESCE(invocation_id::text,''),COALESCE(worker_id,''),status,idempotency_key,started_at,finished_at,COALESCE(error_code,''),COALESCE(error_message,'') FROM step_attempts WHERE run_id=$1 ORDER BY step_id,attempt_number`, runID)
	if err != nil {
		return nil, err
	}
	for attempts.Next() {
		attempt := &StepAttempt{}
		var stepID string
		var finished *time.Time
		if err := attempts.Scan(&attempt.ID, &stepID, &attempt.AttemptNumber, &attempt.InvocationID, &attempt.WorkerID, &attempt.Status, &attempt.IdempotencyKey, &attempt.StartedAt, &finished, &attempt.ErrorCode, &attempt.ErrorMessage); err != nil {
			attempts.Close()
			return nil, err
		}
		if finished != nil {
			attempt.FinishedAt = *finished
		}
		if step := run.Steps[stepID]; step != nil {
			step.Attempts = append(step.Attempts, attempt)
		}
	}
	attempts.Close()
	if err := attempts.Err(); err != nil {
		return nil, err
	}
	return run, nil
}

func (r *PostgresRepository) Update(run *Run, expectedVersion uint64) error {
	if run.Version != expectedVersion+1 {
		return ErrConflict
	}
	ctx := context.Background()
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	command, err := tx.Exec(ctx, `UPDATE runs SET status=$3,plan_version=$4,blocked_on_run_id=NULLIF($5,'')::uuid,deadline=$6,metadata=$7,version=$8,updated_at=$9 WHERE workspace_id=$1 AND id=$2 AND version=$10`, run.WorkspaceID, run.ID, run.Status, run.PlanVersion, run.BlockedOnRunID, nullTime(run.Deadline), runMetadata(run), run.Version, run.UpdatedAt, expectedVersion)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return ErrConflict
	}
	for _, step := range run.Steps {
		if err := upsertStep(ctx, tx, step); err != nil {
			return err
		}
		for _, dependency := range step.DependencyIDs {
			if _, err := tx.Exec(ctx, "INSERT INTO step_dependencies(step_id,dependency_step_id) VALUES($1,$2) ON CONFLICT DO NOTHING", step.ID, dependency); err != nil {
				return err
			}
		}
		for _, attempt := range step.Attempts {
			if _, err := tx.Exec(ctx, `INSERT INTO step_attempts(id,run_id,step_id,attempt_number,invocation_id,worker_id,status,idempotency_key,started_at,finished_at,error_code,error_message) VALUES($1,$2,$3,$4,NULLIF($5,'')::uuid,NULLIF($6,''),$7,$8,$9,$10,NULLIF($11,''),NULLIF($12,'')) ON CONFLICT(step_id,attempt_number) DO UPDATE SET invocation_id=EXCLUDED.invocation_id,worker_id=EXCLUDED.worker_id,status=EXCLUDED.status,finished_at=EXCLUDED.finished_at,error_code=EXCLUDED.error_code,error_message=EXCLUDED.error_message`, attempt.ID, run.ID, step.ID, attempt.AttemptNumber, attempt.InvocationID, attempt.WorkerID, attempt.Status, attempt.IdempotencyKey, attempt.StartedAt, nullTime(attempt.FinishedAt), attempt.ErrorCode, attempt.ErrorMessage); err != nil {
				return err
			}
		}
		if err := upsertDelegation(ctx, tx, run, step); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (r *PostgresRepository) ListActive() ([]*Run, error) {
	ctx := context.Background()
	rows, err := r.pool.Query(ctx, "SELECT workspace_id::text,id::text FROM runs WHERE status <> ALL($1::smallint[])", []int16{int16(RunSucceeded), int16(RunFailed), int16(RunCanceled)})
	if err != nil {
		return nil, err
	}
	type ref struct{ workspace, id string }
	var refs []ref
	for rows.Next() {
		var item ref
		if err := rows.Scan(&item.workspace, &item.id); err != nil {
			rows.Close()
			return nil, err
		}
		refs = append(refs, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	result := make([]*Run, 0, len(refs))
	for _, item := range refs {
		run, err := r.Get(item.workspace, item.id)
		if err != nil {
			return nil, err
		}
		result = append(result, run)
	}
	return result, nil
}

func (r *PostgresRepository) List(workspaceID string) ([]*Run, error) {
	ctx := context.Background()
	rows, err := r.pool.Query(ctx, "SELECT id::text FROM runs WHERE workspace_id=$1 ORDER BY created_at DESC", workspaceID)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var runID string
		if err := rows.Scan(&runID); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, runID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	result := make([]*Run, 0, len(ids))
	for _, runID := range ids {
		run, err := r.Get(workspaceID, runID)
		if err != nil {
			return nil, err
		}
		result = append(result, run)
	}
	return result, nil
}

func upsertStep(ctx context.Context, tx pgx.Tx, step *Step) error {
	_, err := tx.Exec(ctx, `INSERT INTO steps(id,run_id,name,type,actor_id,required_capability,status,input_proto,input_artifact_ids,output_artifact_ids,max_attempts,initial_backoff,max_backoff,backoff_multiplier,timeout,compensation_step_template_id,risk_level,is_pivot,version) VALUES($1,$2,$3,$4,$5,NULLIF($6,''),$7,$8,$9::uuid[],$10::uuid[],$11,$12::interval,$13::interval,$14,$15::interval,NULLIF($16,''),$17,$18,$19) ON CONFLICT(id) DO UPDATE SET status=EXCLUDED.status,input_proto=EXCLUDED.input_proto,input_artifact_ids=EXCLUDED.input_artifact_ids,output_artifact_ids=EXCLUDED.output_artifact_ids,max_attempts=EXCLUDED.max_attempts,initial_backoff=EXCLUDED.initial_backoff,max_backoff=EXCLUDED.max_backoff,backoff_multiplier=EXCLUDED.backoff_multiplier,timeout=EXCLUDED.timeout,risk_level=EXCLUDED.risk_level,is_pivot=EXCLUDED.is_pivot,version=EXCLUDED.version`, step.ID, step.RunID, step.Name, step.Type, step.ActorID, step.RequiredCapability, step.Status, step.Input, nonNilStrings(step.InputArtifactIDs), nonNilStrings(step.OutputArtifactIDs), step.Retry.MaxAttempts, step.Retry.InitialBackoff.String(), step.Retry.MaxBackoff.String(), step.Retry.Multiplier, step.Timeout.String(), step.CompensationStepTemplateID, step.RiskLevel, step.Pivot, step.Version)
	return err
}
func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}
func nullTime(value time.Time) any {
	if value.IsZero() {
		return nil
	}
	return value
}

const conversationMetadataPrefix = "pos.conversation."

func runMetadata(run *Run) map[string]string {
	metadata := ensureMap(run.Metadata)
	values := map[string]string{
		"provider": run.Conversation.Provider, "provider_account_id": run.Conversation.ProviderAccountID,
		"external_user_id": run.Conversation.ExternalUserID, "external_chat_id": run.Conversation.ExternalChatID,
		"external_thread_id": run.Conversation.ExternalThreadID, "mode": run.Conversation.Mode,
	}
	for key, value := range values {
		if value != "" {
			metadata[conversationMetadataPrefix+key] = value
		}
	}
	return metadata
}

func loadConversation(run *Run) {
	run.Conversation = ConversationRef{
		Provider: run.Metadata[conversationMetadataPrefix+"provider"], ProviderAccountID: run.Metadata[conversationMetadataPrefix+"provider_account_id"],
		ExternalUserID: run.Metadata[conversationMetadataPrefix+"external_user_id"], ExternalChatID: run.Metadata[conversationMetadataPrefix+"external_chat_id"],
		ExternalThreadID: run.Metadata[conversationMetadataPrefix+"external_thread_id"], Mode: run.Metadata[conversationMetadataPrefix+"mode"],
	}
}

func upsertDelegation(ctx context.Context, tx pgx.Tx, run *Run, step *Step) error {
	if !strings.HasPrefix(step.Type, "delegate.") || step.ActorID == run.CreatedBy {
		return nil
	}
	status := "pending"
	var completedAt any
	switch step.Status {
	case StepRunning:
		status = "running"
	case StepSucceeded:
		status, completedAt = "succeeded", run.UpdatedAt
	case StepFailed, StepCanceled:
		status, completedAt = "failed", run.UpdatedAt
	case StepBlocked:
		status = "blocked"
	}
	_, err := tx.Exec(ctx, `INSERT INTO delegations(workspace_id,run_id,step_id,delegated_by_actor_id,delegated_to_actor_id,objective,status,output_artifact_ids,completed_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8::uuid[],$9)
		ON CONFLICT(run_id,step_id) DO UPDATE SET status=EXCLUDED.status,output_artifact_ids=EXCLUDED.output_artifact_ids,completed_at=EXCLUDED.completed_at`, run.WorkspaceID, run.ID, step.ID, run.CreatedBy, step.ActorID, string(step.Input), status, nonNilStrings(step.OutputArtifactIDs), completedAt)
	return err
}

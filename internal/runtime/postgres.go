package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sigaziev/agents-chat-pos/internal/id"
	"github.com/sigaziev/agents-chat-pos/internal/workflow"
)

type PostgresInvocationStore struct {
	pool   *pgxpool.Pool
	shards uint32
}

func NewPostgresInvocationStore(pool *pgxpool.Pool, shards uint32) *PostgresInvocationStore {
	if shards == 0 {
		shards = 16
	}
	return &PostgresInvocationStore{pool: pool, shards: shards}
}

func (s *PostgresInvocationStore) Start(request workflow.InvocationRequest) (string, bool, error) {
	ctx := context.Background()
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return "", false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var actorInstanceID string
	if err := tx.QueryRow(ctx, "SELECT id::text FROM agent_instances WHERE workspace_id=$1 AND actor_id=$2 AND enabled", request.WorkspaceID, request.ActorID).Scan(&actorInstanceID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", false, errors.New("actor not registered")
		}
		return "", false, err
	}
	artifactIDs := request.ArtifactIDs
	if artifactIDs == nil {
		artifactIDs = []string{}
	}
	command, err := tx.Exec(ctx, `INSERT INTO actor_invocations(id,workspace_id,actor_instance_id,run_id,step_id,status,invocation_idempotency_key,input_proto,artifact_ids,deadline) VALUES($1,$2,$3,$4,$5,'ready',$6,$7,$8::uuid[],$9) ON CONFLICT(actor_instance_id,invocation_idempotency_key) DO NOTHING`, request.ID, request.WorkspaceID, actorInstanceID, request.RunID, request.StepID, request.IdempotencyKey, request.Input, artifactIDs, nullTime(request.Deadline))
	if err != nil {
		return "", false, err
	}
	if command.RowsAffected() == 0 {
		var existing string
		if err := tx.QueryRow(ctx, "SELECT id::text FROM actor_invocations WHERE actor_instance_id=$1 AND invocation_idempotency_key=$2", actorInstanceID, request.IdempotencyKey).Scan(&existing); err != nil {
			return "", false, err
		}
		if err := tx.Commit(ctx); err != nil {
			return "", false, err
		}
		return existing, true, nil
	}
	payload, err := json.Marshal(map[string]string{"invocation_id": request.ID, "workspace_id": request.WorkspaceID})
	if err != nil {
		return "", false, err
	}
	subject := fmt.Sprintf("pos.job.actor.%d", shard(request.ActorID, s.shards))
	if _, err := tx.Exec(ctx, "INSERT INTO outbox(id,event_id,subject,payload) VALUES($1,NULL,$2,$3)", id.New(), subject, payload); err != nil {
		return "", false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", false, err
	}
	return request.ID, false, nil
}

type ClaimedInvocation struct {
	Request    workflow.InvocationRequest
	LeaseToken string
}

func (s *PostgresInvocationStore) Claim(ctx context.Context, invocationID, workerID string, leaseDuration time.Duration) (ClaimedInvocation, error) {
	if leaseDuration <= 0 {
		leaseDuration = time.Minute
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ClaimedInvocation{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var claimed ClaimedInvocation
	var artifactIDs []string
	var deadline *time.Time
	err = tx.QueryRow(ctx, `SELECT i.id::text,i.workspace_id::text,a.actor_id,i.run_id::text,i.step_id::text,COALESCE(s.required_capability,''),i.input_proto,i.artifact_ids::text[],i.invocation_idempotency_key,i.deadline FROM actor_invocations i JOIN agent_instances a ON a.id=i.actor_instance_id JOIN steps s ON s.id=i.step_id WHERE i.id=$1 AND (i.status IN ('ready','failed_retryable') OR (i.status='running' AND i.lease_expires_at<now())) FOR UPDATE OF i`, invocationID).Scan(&claimed.Request.ID, &claimed.Request.WorkspaceID, &claimed.Request.ActorID, &claimed.Request.RunID, &claimed.Request.StepID, &claimed.Request.Capability, &claimed.Request.Input, &artifactIDs, &claimed.Request.IdempotencyKey, &deadline)
	if errors.Is(err, pgx.ErrNoRows) {
		return ClaimedInvocation{}, errors.New("invocation not claimable")
	}
	if err != nil {
		return ClaimedInvocation{}, err
	}
	claimed.Request.ArtifactIDs = artifactIDs
	if deadline != nil {
		claimed.Request.Deadline = *deadline
	}
	claimed.LeaseToken = id.New()
	command, err := tx.Exec(ctx, "UPDATE actor_invocations SET status='running',lease_owner=$2,lease_token=$3,lease_expires_at=now()+$4::interval,version=version+1,updated_at=now() WHERE id=$1", invocationID, workerID, claimed.LeaseToken, leaseDuration.String())
	if err != nil {
		return ClaimedInvocation{}, err
	}
	if command.RowsAffected() != 1 {
		return ClaimedInvocation{}, errors.New("lease lost")
	}
	if err := tx.Commit(ctx); err != nil {
		return ClaimedInvocation{}, err
	}
	return claimed, nil
}

func (s *PostgresInvocationStore) ClaimNext(ctx context.Context, workerID string, leaseDuration time.Duration) (ClaimedInvocation, error) {
	var invocationID string
	err := s.pool.QueryRow(ctx, `SELECT id::text FROM actor_invocations
		WHERE status IN ('ready','failed_retryable') OR (status='running' AND lease_expires_at<now())
		ORDER BY created_at LIMIT 1`).Scan(&invocationID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ClaimedInvocation{}, ErrNoInvocation
	}
	if err != nil {
		return ClaimedInvocation{}, err
	}
	return s.Claim(ctx, invocationID, workerID, leaseDuration)
}

func (s *PostgresInvocationStore) Complete(ctx context.Context, invocationID, leaseToken, status string, result workflow.InvocationResult) error {
	artifactIDs := result.ArtifactIDs
	if artifactIDs == nil {
		artifactIDs = []string{}
	}
	command, err := s.pool.Exec(ctx, `UPDATE actor_invocations SET status=$3,result_proto=$4,result_artifact_ids=$5::uuid[],error_code=NULLIF($6,''),error_message=NULLIF($7,''),result_retryable=$8,result_unknown_effect=$9,result_capability_gap=NULLIF($10,''),lease_owner=NULL,lease_token=NULL,lease_expires_at=NULL,version=version+1,updated_at=now() WHERE id=$1 AND lease_token=$2 AND status='running'`, invocationID, leaseToken, status, result.Output, artifactIDs, result.ErrorCode, result.ErrorMessage, result.Retryable, result.UnknownEffect, result.CapabilityGap)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return errors.New("invocation completion rejected: lease lost")
	}
	return nil
}

func (s *PostgresInvocationStore) Renew(ctx context.Context, invocationID, leaseToken string, lease time.Duration) error {
	if lease <= 0 {
		lease = time.Minute
	}
	command, err := s.pool.Exec(ctx, `UPDATE actor_invocations SET lease_expires_at=now()+$3::interval,updated_at=now() WHERE id=$1 AND lease_token=$2 AND status='running'`, invocationID, leaseToken, lease.String())
	if err == nil && command.RowsAffected() != 1 {
		return errors.New("invocation renewal rejected: lease lost")
	}
	return err
}

func (s *PostgresInvocationStore) Undispatched(ctx context.Context, limit int) ([]workflow.InvocationResult, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `SELECT id::text,run_id::text,step_id::text,result_artifact_ids::text[],result_proto,COALESCE(error_code,''),COALESCE(error_message,''),result_retryable,result_unknown_effect,COALESCE(result_capability_gap,'') FROM actor_invocations WHERE status IN ('succeeded','failed','blocked') AND result_dispatched_at IS NULL ORDER BY updated_at LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var results []workflow.InvocationResult
	for rows.Next() {
		var result workflow.InvocationResult
		if err := rows.Scan(&result.InvocationID, &result.RunID, &result.StepID, &result.ArtifactIDs, &result.Output, &result.ErrorCode, &result.ErrorMessage, &result.Retryable, &result.UnknownEffect, &result.CapabilityGap); err != nil {
			return nil, err
		}
		results = append(results, result)
	}
	return results, rows.Err()
}

func (s *PostgresInvocationStore) MarkDispatched(ctx context.Context, invocationID string) error {
	_, err := s.pool.Exec(ctx, `UPDATE actor_invocations SET result_dispatched_at=COALESCE(result_dispatched_at,now()),updated_at=now() WHERE id=$1`, invocationID)
	return err
}

var ErrNoInvocation = errors.New("no claimable invocation")

func shard(actorID string, count uint32) uint32 {
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(actorID))
	return hash.Sum32() % count
}
func nullTime(value time.Time) any {
	if value.IsZero() {
		return nil
	}
	return value
}

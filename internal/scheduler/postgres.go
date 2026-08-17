package scheduler

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sigaziev/agents-chat-pos/internal/id"
)

type PostgresScheduler struct{ pool *pgxpool.Pool }

func NewPostgres(pool *pgxpool.Pool) *PostgresScheduler { return &PostgresScheduler{pool: pool} }
func (s *PostgresScheduler) After(ctx context.Context, workspaceID string, delay time.Duration, command Command) (Schedule, error) {
	if workspaceID == "" || delay < 0 || command.Type == "" {
		return Schedule{}, errors.New("invalid schedule")
	}
	now := time.Now().UTC()
	schedule := Schedule{ID: id.New(), WorkspaceID: workspaceID, TriggerType: "absolute", Expression: delay.String(), Timezone: "UTC", Command: command, Enabled: true, NextFireAt: now.Add(delay)}
	if schedule.Command.IdempotencyKey == "" {
		schedule.Command.IdempotencyKey = schedule.ID
	}
	err := s.pool.QueryRow(ctx, `INSERT INTO schedules(id,workspace_id,trigger_type,expression,timezone,command_type,command_proto,command_idempotency_key,enabled,next_fire_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,true,$9) ON CONFLICT(workspace_id,command_idempotency_key) DO UPDATE SET updated_at=now() RETURNING id::text`, schedule.ID, schedule.WorkspaceID, schedule.TriggerType, schedule.Expression, schedule.Timezone, command.Type, command.Payload, schedule.Command.IdempotencyKey, schedule.NextFireAt).Scan(&schedule.ID)
	return schedule, err
}

func (s *PostgresScheduler) At(ctx context.Context, workspaceID string, at time.Time, timezone string, command Command) (Schedule, error) {
	if workspaceID == "" || at.IsZero() || command.Type == "" {
		return Schedule{}, errors.New("invalid schedule")
	}
	if timezone == "" {
		timezone = "UTC"
	}
	if _, err := time.LoadLocation(timezone); err != nil {
		return Schedule{}, errors.New("invalid schedule timezone")
	}
	schedule := Schedule{ID: id.New(), WorkspaceID: workspaceID, TriggerType: "absolute", Expression: at.Format(time.RFC3339), Timezone: timezone, Command: command, Enabled: true, NextFireAt: at.UTC()}
	if schedule.Command.IdempotencyKey == "" {
		schedule.Command.IdempotencyKey = schedule.ID
	}
	err := s.pool.QueryRow(ctx, `INSERT INTO schedules(id,workspace_id,trigger_type,expression,timezone,command_type,command_proto,command_idempotency_key,enabled,next_fire_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,true,$9) ON CONFLICT(workspace_id,command_idempotency_key) DO UPDATE SET updated_at=now() RETURNING id::text`, schedule.ID, schedule.WorkspaceID, schedule.TriggerType, schedule.Expression, schedule.Timezone, command.Type, command.Payload, schedule.Command.IdempotencyKey, schedule.NextFireAt).Scan(&schedule.ID)
	return schedule, err
}

func (s *PostgresScheduler) Every(ctx context.Context, workspaceID string, firstAt time.Time, interval time.Duration, command Command) (Schedule, error) {
	return s.EveryInTimezone(ctx, workspaceID, firstAt, interval, "UTC", command)
}

func (s *PostgresScheduler) EveryInTimezone(ctx context.Context, workspaceID string, firstAt time.Time, interval time.Duration, timezone string, command Command) (Schedule, error) {
	if workspaceID == "" || firstAt.IsZero() || interval <= 0 || command.Type == "" {
		return Schedule{}, errors.New("invalid recurring schedule")
	}
	if timezone == "" {
		timezone = "UTC"
	}
	if _, err := time.LoadLocation(timezone); err != nil {
		return Schedule{}, errors.New("invalid schedule timezone")
	}
	schedule := Schedule{ID: id.New(), WorkspaceID: workspaceID, TriggerType: "interval", Expression: interval.String(), Timezone: timezone, Command: command, Enabled: true, NextFireAt: firstAt.UTC(), RepeatInterval: interval}
	if schedule.Command.IdempotencyKey == "" {
		schedule.Command.IdempotencyKey = schedule.ID
	}
	err := s.pool.QueryRow(ctx, `INSERT INTO schedules(id,workspace_id,trigger_type,expression,timezone,command_type,command_proto,command_idempotency_key,enabled,next_fire_at,repeat_interval) VALUES($1,$2,$3,$4,$5,$6,$7,$8,true,$9,$10::interval) ON CONFLICT(workspace_id,command_idempotency_key) DO UPDATE SET updated_at=now() RETURNING id::text`, schedule.ID, schedule.WorkspaceID, schedule.TriggerType, schedule.Expression, schedule.Timezone, command.Type, command.Payload, schedule.Command.IdempotencyKey, schedule.NextFireAt, interval.String()).Scan(&schedule.ID)
	return schedule, err
}

func (s *PostgresScheduler) ClaimDue(ctx context.Context, workerID string, lease time.Duration) (Schedule, error) {
	if workerID == "" {
		return Schedule{}, errors.New("scheduler worker id is required")
	}
	if lease <= 0 {
		lease = time.Minute
	}
	var result Schedule
	var repeatSeconds *float64
	err := s.pool.QueryRow(ctx, `WITH candidate AS (
		SELECT id FROM schedules WHERE enabled AND next_fire_at<=now() AND (lease_expires_at IS NULL OR lease_expires_at<now()) ORDER BY next_fire_at FOR UPDATE SKIP LOCKED LIMIT 1
	) UPDATE schedules s SET lease_owner=$1,lease_expires_at=now()+$2::interval,updated_at=now() FROM candidate WHERE s.id=candidate.id
	RETURNING s.id::text,s.workspace_id::text,s.trigger_type,s.expression,s.timezone,s.command_type,s.command_proto,s.enabled,s.next_fire_at,EXTRACT(EPOCH FROM s.repeat_interval)::float8`, workerID, lease.String()).Scan(&result.ID, &result.WorkspaceID, &result.TriggerType, &result.Expression, &result.Timezone, &result.Command.Type, &result.Command.Payload, &result.Enabled, &result.NextFireAt, &repeatSeconds)
	if errors.Is(err, pgx.ErrNoRows) {
		return Schedule{}, ErrNoDueSchedule
	}
	if repeatSeconds != nil {
		result.RepeatInterval = time.Duration(*repeatSeconds * float64(time.Second))
	}
	return result, err
}

var ErrNoDueSchedule = errors.New("no due schedule")

func (s *PostgresScheduler) Complete(ctx context.Context, schedule Schedule, workerID string, operationErr error) error {
	if operationErr != nil {
		_, err := s.pool.Exec(ctx, `UPDATE schedules SET lease_owner=NULL,lease_expires_at=NULL,next_fire_at=now()+interval '10 seconds',last_error=$3,updated_at=now() WHERE id=$1 AND lease_owner=$2`, schedule.ID, workerID, operationErr.Error())
		return err
	}
	if schedule.RepeatInterval > 0 {
		_, err := s.pool.Exec(ctx, `UPDATE schedules SET lease_owner=NULL,lease_expires_at=NULL,last_fire_at=now(),next_fire_at=CASE WHEN next_fire_at+$3::interval<=now() THEN now()+$3::interval ELSE next_fire_at+$3::interval END,last_error=NULL,version=version+1,updated_at=now() WHERE id=$1 AND lease_owner=$2`, schedule.ID, workerID, schedule.RepeatInterval.String())
		return err
	}
	_, err := s.pool.Exec(ctx, `UPDATE schedules SET enabled=false,lease_owner=NULL,lease_expires_at=NULL,last_fire_at=now(),next_fire_at=NULL,last_error=NULL,version=version+1,updated_at=now() WHERE id=$1 AND lease_owner=$2`, schedule.ID, workerID)
	return err
}

func (s *PostgresScheduler) DispatchDue(ctx context.Context, workerID string, limit int, handler Handler) (int, error) {
	if limit <= 0 {
		limit = 100
	}
	for processed := 0; processed < limit; processed++ {
		schedule, err := s.ClaimDue(ctx, workerID, time.Minute)
		if errors.Is(err, ErrNoDueSchedule) {
			return processed, nil
		}
		if err != nil {
			return processed, err
		}
		if handler != nil {
			err = handler(ctx, schedule)
		}
		if completeErr := s.Complete(context.WithoutCancel(ctx), schedule, workerID, err); completeErr != nil {
			return processed, completeErr
		}
	}
	return limit, nil
}
func (s *PostgresScheduler) EnqueueDue(ctx context.Context, limit int) (int, error) {
	if limit <= 0 {
		limit = 100
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	rows, err := tx.Query(ctx, `SELECT id::text,workspace_id::text,command_type,command_proto FROM schedules WHERE enabled AND next_fire_at<=now() ORDER BY next_fire_at FOR UPDATE SKIP LOCKED LIMIT $1`, limit)
	if err != nil {
		return 0, err
	}
	type due struct {
		id, workspaceID, commandType string
		payload                      []byte
	}
	var schedules []due
	for rows.Next() {
		var item due
		if err := rows.Scan(&item.id, &item.workspaceID, &item.commandType, &item.payload); err != nil {
			rows.Close()
			return 0, err
		}
		schedules = append(schedules, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, item := range schedules {
		envelope, err := json.Marshal(map[string]any{"schedule_id": item.id, "workspace_id": item.workspaceID, "command_type": item.commandType, "command": item.payload})
		if err != nil {
			return 0, err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO outbox(id,event_id,subject,payload) VALUES($1,NULL,'pos.job.scheduler',$2)", id.New(), envelope); err != nil {
			return 0, err
		}
		if _, err := tx.Exec(ctx, "UPDATE schedules SET enabled=false,last_fire_at=now(),next_fire_at=NULL,version=version+1,updated_at=now() WHERE id=$1", item.id); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return len(schedules), nil
}

var _ = pgx.ErrNoRows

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
	_, err := s.pool.Exec(ctx, `INSERT INTO schedules(id,workspace_id,trigger_type,expression,timezone,command_type,command_proto,enabled,next_fire_at) VALUES($1,$2,$3,$4,$5,$6,$7,true,$8)`, schedule.ID, schedule.WorkspaceID, schedule.TriggerType, schedule.Expression, schedule.Timezone, command.Type, command.Payload, schedule.NextFireAt)
	return schedule, err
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

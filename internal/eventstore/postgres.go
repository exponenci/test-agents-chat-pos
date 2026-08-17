package eventstore

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sigaziev/agents-chat-pos/internal/id"
	"github.com/sigaziev/agents-chat-pos/internal/platform"
)

type PostgresStore struct{ pool *pgxpool.Pool }

func NewPostgres(pool *pgxpool.Pool) *PostgresStore { return &PostgresStore{pool: pool} }

func (s *PostgresStore) Append(ctx context.Context, workspaceID, aggregateType, aggregateID string, expectedVersion uint64, drafts []Draft) ([]platform.Event, error) {
	if workspaceID == "" || aggregateType == "" || aggregateID == "" || len(drafts) == 0 {
		return nil, errors.New("invalid append")
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	lockKey := workspaceID + ":" + aggregateType + ":" + aggregateID
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", lockKey); err != nil {
		return nil, err
	}
	var current uint64
	if err := tx.QueryRow(ctx, "SELECT COALESCE(MAX(aggregate_version), 0) FROM events WHERE workspace_id=$1 AND aggregate_type=$2 AND aggregate_id=$3", workspaceID, aggregateType, aggregateID).Scan(&current); err != nil {
		return nil, err
	}
	if current != expectedVersion {
		return nil, ErrWrongExpectedVersion
	}
	now := time.Now().UTC()
	result := make([]platform.Event, 0, len(drafts))
	for i, draft := range drafts {
		occurred := draft.OccurredAt
		if occurred.IsZero() {
			occurred = now
		}
		attributes := draft.Attributes
		if attributes == nil {
			attributes = map[string]string{}
		}
		event := platform.Event{ID: id.New(), WorkspaceID: workspaceID, AggregateType: aggregateType, AggregateID: aggregateID, AggregateVersion: current + uint64(i) + 1, Type: draft.Type, SchemaVersion: draft.SchemaVersion, OccurredAt: occurred, RecordedAt: now, ProducedByType: draft.ProducedByType, ProducedByID: draft.ProducedByID, CorrelationID: draft.CorrelationID, CausationID: draft.CausationID, IdempotencyKey: draft.IdempotencyKey, Payload: draft.Payload, Attributes: attributes}
		_, err := tx.Exec(ctx, `INSERT INTO events(id,workspace_id,aggregate_type,aggregate_id,aggregate_version,event_type,schema_version,occurred_at,recorded_at,produced_by_type,produced_by_id,correlation_id,causation_id,idempotency_key,payload_type,payload_proto,attributes) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,NULLIF($12,'')::uuid,NULLIF($13,'')::uuid,NULLIF($14,''),$15,$16,$17)`, event.ID, workspaceID, aggregateType, aggregateID, event.AggregateVersion, event.Type, event.SchemaVersion, event.OccurredAt, event.RecordedAt, event.ProducedByType, event.ProducedByID, event.CorrelationID, event.CausationID, event.IdempotencyKey, event.Type, event.Payload, event.Attributes)
		if err != nil {
			return nil, err
		}
		subject := fmt.Sprintf("pos.event.workspace.%s.%s", workspaceID, event.Type)
		if _, err := tx.Exec(ctx, "INSERT INTO outbox(id,event_id,subject,payload) VALUES($1,$2,$3,$4)", id.New(), event.ID, subject, event.Payload); err != nil {
			return nil, err
		}
		result = append(result, event)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return result, nil
}

func (s *PostgresStore) FlushOutbox(ctx context.Context, publisher platform.Publisher, limit int) error {
	if limit <= 0 {
		limit = 100
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	rows, err := tx.Query(ctx, "SELECT id::text,subject,payload FROM outbox WHERE published_at IS NULL ORDER BY created_at FOR UPDATE SKIP LOCKED LIMIT $1", limit)
	if err != nil {
		return err
	}
	type message struct {
		id, subject string
		payload     []byte
	}
	var messages []message
	for rows.Next() {
		var m message
		if err := rows.Scan(&m.id, &m.subject, &m.payload); err != nil {
			rows.Close()
			return err
		}
		messages = append(messages, m)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, message := range messages {
		if err := publisher.Publish(message.subject, message.payload); err != nil {
			_, _ = tx.Exec(ctx, "UPDATE outbox SET attempts=attempts+1,last_error=$2 WHERE id=$1", message.id, err.Error())
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE outbox SET published_at=now(),attempts=attempts+1,last_error=NULL WHERE id=$1", message.id); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

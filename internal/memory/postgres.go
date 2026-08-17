package memory

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sigaziev/agents-chat-pos/internal/id"
)

type PostgresStore struct{ pool *pgxpool.Pool }

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore { return &PostgresStore{pool: pool} }
func (s *PostgresStore) Put(ctx context.Context, record Record) (Record, error) {
	if record.WorkspaceID == "" || record.Subject == "" || record.Content == "" || len(record.Provenance) == 0 {
		return Record{}, errors.New("memory requires workspace, content and provenance")
	}
	if record.ID == "" {
		record.ID = id.New()
	}
	if record.Attributes == nil {
		record.Attributes = map[string]string{}
	}
	now := time.Now().UTC()
	if record.CreatedAt.IsZero() {
		record.CreatedAt = now
	}
	record.UpdatedAt = now
	provenance, err := json.Marshal(record.Provenance)
	if err != nil {
		return Record{}, err
	}
	_, err = s.pool.Exec(ctx, `INSERT INTO memory_records(id,workspace_id,kind,subject,content,confidence,valid_from,valid_until,last_confirmed_at,provenance,attributes,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) ON CONFLICT(id) DO UPDATE SET subject=EXCLUDED.subject,content=EXCLUDED.content,confidence=EXCLUDED.confidence,valid_from=EXCLUDED.valid_from,valid_until=EXCLUDED.valid_until,last_confirmed_at=EXCLUDED.last_confirmed_at,provenance=EXCLUDED.provenance,attributes=EXCLUDED.attributes,updated_at=EXCLUDED.updated_at`, record.ID, record.WorkspaceID, record.Kind, record.Subject, record.Content, record.Confidence, nullTime(record.ValidFrom), nullTime(record.ValidUntil), nullTime(record.LastConfirmedAt), provenance, record.Attributes, record.CreatedAt, record.UpdatedAt)
	return record, err
}
func (s *PostgresStore) Search(ctx context.Context, workspaceID, query string, kinds []Kind, limit int, relevantAt time.Time) ([]Record, error) {
	if limit <= 0 {
		limit = 10
	}
	if relevantAt.IsZero() {
		relevantAt = time.Now().UTC()
	}
	kindValues := make([]int16, len(kinds))
	for i, kind := range kinds {
		kindValues[i] = int16(kind)
	}
	rows, err := s.pool.Query(ctx, `SELECT id::text,workspace_id::text,kind,subject,content,confidence,valid_from,valid_until,last_confirmed_at,provenance,attributes,created_at,updated_at FROM memory_records WHERE workspace_id=$1 AND (cardinality($3::smallint[])=0 OR kind=ANY($3::smallint[])) AND (valid_from IS NULL OR valid_from<=$4) AND (valid_until IS NULL OR valid_until>$4) AND ($2='' OR to_tsvector('simple',subject||' '||content)@@plainto_tsquery('simple',$2)) ORDER BY CASE WHEN $2='' THEN 0 ELSE ts_rank_cd(to_tsvector('simple',subject||' '||content),plainto_tsquery('simple',$2)) END DESC,confidence DESC,last_confirmed_at DESC NULLS LAST LIMIT $5`, workspaceID, query, kindValues, relevantAt, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []Record
	for rows.Next() {
		var record Record
		var kind int16
		var validFrom, validUntil, confirmed *time.Time
		var provenance []byte
		if err := rows.Scan(&record.ID, &record.WorkspaceID, &kind, &record.Subject, &record.Content, &record.Confidence, &validFrom, &validUntil, &confirmed, &provenance, &record.Attributes, &record.CreatedAt, &record.UpdatedAt); err != nil {
			return nil, err
		}
		record.Kind = Kind(kind)
		if validFrom != nil {
			record.ValidFrom = *validFrom
		}
		if validUntil != nil {
			record.ValidUntil = *validUntil
		}
		if confirmed != nil {
			record.LastConfirmedAt = *confirmed
		}
		if err := json.Unmarshal(provenance, &record.Provenance); err != nil {
			return nil, err
		}
		result = append(result, record)
	}
	return result, rows.Err()
}
func (s *PostgresStore) Forget(ctx context.Context, workspaceID string, ids ...string) (int, error) {
	command, err := s.pool.Exec(ctx, "DELETE FROM memory_records WHERE workspace_id=$1 AND id=ANY($2::uuid[])", workspaceID, ids)
	if err != nil {
		return 0, err
	}
	return int(command.RowsAffected()), nil
}
func nullTime(value time.Time) any {
	if value.IsZero() {
		return nil
	}
	return value
}

var _ = pgx.ErrNoRows

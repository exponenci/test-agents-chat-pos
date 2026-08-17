package policy

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sigaziev/agents-chat-pos/internal/id"
)

type PostgresApprovalStore struct{ pool *pgxpool.Pool }

func NewPostgresApprovalStore(pool *pgxpool.Pool) *PostgresApprovalStore {
	return &PostgresApprovalStore{pool: pool}
}
func (s *PostgresApprovalStore) Issue(workspaceID, runID, stepID, actorID, toolName, argsHash string, risk uint8) (string, error) {
	if workspaceID == "" || runID == "" || stepID == "" || actorID == "" || toolName == "" || argsHash == "" || risk > 4 {
		return "", errors.New("invalid approval request")
	}
	token := id.New() + id.New()
	digest := sha256.Sum256([]byte(token))
	_, err := s.pool.Exec(context.Background(), `INSERT INTO approvals(id,workspace_id,run_id,step_id,actor_id,tool_name,normalized_args_hash,risk_level,token_hash,status,expires_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,'pending',$10)`, id.New(), workspaceID, runID, stepID, actorID, toolName, argsHash, risk, hex.EncodeToString(digest[:]), time.Now().UTC().Add(15*time.Minute))
	return token, err
}
func (s *PostgresApprovalStore) Consume(token, actorID, toolName, argsHash string, risk uint8) error {
	digest := sha256.Sum256([]byte(token))
	candidate := hex.EncodeToString(digest[:])
	ctx := context.Background()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var approvalID, storedHash, status, storedActor, storedTool, storedArgs string
	var storedRisk int16
	var expires time.Time
	err = tx.QueryRow(ctx, `SELECT id::text,token_hash,status,actor_id,tool_name,normalized_args_hash,risk_level,expires_at FROM approvals WHERE token_hash=$1 FOR UPDATE`, candidate).Scan(&approvalID, &storedHash, &status, &storedActor, &storedTool, &storedArgs, &storedRisk, &expires)
	if errors.Is(err, pgx.ErrNoRows) {
		return errors.New("approval token invalid")
	}
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare([]byte(candidate), []byte(storedHash)) != 1 {
		return errors.New("approval token invalid")
	}
	if status != "pending" {
		return errors.New("approval token already used")
	}
	if !time.Now().Before(expires) {
		_, _ = tx.Exec(ctx, "UPDATE approvals SET status='expired' WHERE id=$1", approvalID)
		_ = tx.Commit(ctx)
		return errors.New("approval token expired")
	}
	if storedActor != actorID || storedTool != toolName || storedArgs != argsHash || uint8(storedRisk) != risk {
		return errors.New("approval does not match immutable action digest")
	}
	if _, err := tx.Exec(ctx, "UPDATE approvals SET status='approved',approved_at=now() WHERE id=$1", approvalID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

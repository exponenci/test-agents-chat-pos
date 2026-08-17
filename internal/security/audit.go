package security

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5/pgxpool"
)

type AuditEntry struct {
	WorkspaceID, PrincipalType, PrincipalID string
	Action, ResourceType, ResourceID        string
	Outcome                                 string
	Details                                 map[string]any
}

type AuditLog struct{ pool *pgxpool.Pool }

func NewAuditLog(pool *pgxpool.Pool) *AuditLog { return &AuditLog{pool: pool} }

func (l *AuditLog) Record(ctx context.Context, entry AuditEntry) error {
	details, err := json.Marshal(entry.Details)
	if err != nil {
		return err
	}
	_, err = l.pool.Exec(ctx, `INSERT INTO audit_log(workspace_id,principal_type,principal_id,action,resource_type,resource_id,outcome,details) VALUES(NULLIF($1,'')::uuid,$2,$3,$4,$5,$6,$7,$8)`, entry.WorkspaceID, entry.PrincipalType, entry.PrincipalID, entry.Action, entry.ResourceType, entry.ResourceID, entry.Outcome, details)
	return err
}

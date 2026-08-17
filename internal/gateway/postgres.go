package gateway

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresResolver persists the transport-to-workspace route before a Run is
// started. Repeated messages refresh the trusted actor and conversation mode.
type PostgresResolver struct {
	pool               *pgxpool.Pool
	defaultWorkspaceID string
	defaultUserRef     string
}

func NewPostgresResolver(pool *pgxpool.Pool, defaultWorkspaceID, defaultUserRef string) *PostgresResolver {
	return &PostgresResolver{pool: pool, defaultWorkspaceID: defaultWorkspaceID, defaultUserRef: defaultUserRef}
}

func (r *PostgresResolver) Resolve(ctx context.Context, identity Identity, actorID string) (string, string, error) {
	if r.pool == nil || r.defaultWorkspaceID == "" || r.defaultUserRef == "" || identity.Provider == "" || identity.ProviderAccountID == "" || identity.ExternalChatID == "" || actorID == "" {
		return "", "", errors.New("incomplete conversation binding")
	}
	mode := identity.ConversationMode
	if mode != "private" && mode != "group" {
		mode = "group"
	}
	query := `INSERT INTO conversation_bindings(workspace_id,user_ref,provider,provider_account_id,external_user_id,external_chat_id,external_thread_id,mode,actor_id)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT(provider,provider_account_id,external_chat_id,external_thread_id) DO UPDATE
		SET workspace_id=EXCLUDED.workspace_id,user_ref=EXCLUDED.user_ref,external_user_id=EXCLUDED.external_user_id,mode=EXCLUDED.mode,actor_id=EXCLUDED.actor_id,enabled=true,updated_at=now()
		RETURNING workspace_id::text,user_ref`
	var workspaceID, userRef string
	err := r.pool.QueryRow(ctx, query, r.defaultWorkspaceID, r.defaultUserRef, identity.Provider, identity.ProviderAccountID, identity.ExternalUserID, identity.ExternalChatID, identity.ExternalThreadID, mode, actorID).Scan(&workspaceID, &userRef)
	return workspaceID, userRef, err
}

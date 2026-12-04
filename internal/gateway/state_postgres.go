package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresState struct {
	pool *pgxpool.Pool
}

func NewPostgresState(pool *pgxpool.Pool) *PostgresState { return &PostgresState{pool: pool} }

func (s *PostgresState) Pool() *pgxpool.Pool { return s.pool }

func (s *PostgresState) RecordInbound(ctx context.Context, workspaceID, actorID string, message InboundMessage) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO conversation_messages(workspace_id,provider,provider_account_id,external_chat_id,external_thread_id,actor_id,direction,external_message_id,body,metadata) VALUES($1,$2,$3,$4,$5,$6,'inbound',$7,$8,$9)`, workspaceID, message.Identity.Provider, message.Identity.ProviderAccountID, message.Identity.ExternalChatID, message.Identity.ExternalThreadID, actorID, message.ExternalMessageID, message.Text, map[string]any{"external_user_id": message.Identity.ExternalUserID, "reply_to": message.ReplyToExternalMessageID})
	return err
}

func (s *PostgresState) RecordOutbound(ctx context.Context, identity Identity, body string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO conversation_messages(workspace_id,provider,provider_account_id,external_chat_id,external_thread_id,actor_id,direction,body)
		SELECT workspace_id,provider,provider_account_id,external_chat_id,external_thread_id,actor_id,'outbound',$5 FROM conversation_bindings WHERE provider=$1 AND provider_account_id=$2 AND external_chat_id=$3 AND external_thread_id=$4 AND enabled`, identity.Provider, identity.ProviderAccountID, identity.ExternalChatID, identity.ExternalThreadID, body)
	return err
}

func (s *PostgresState) BeginInbound(ctx context.Context, message InboundMessage) (IngestResult, bool, error) {
	command, err := s.pool.Exec(ctx, `INSERT INTO gateway_inbox(provider,provider_account_id,external_message_id,status)
		VALUES($1,$2,$3,'processing') ON CONFLICT DO NOTHING`, message.Identity.Provider, message.Identity.ProviderAccountID, message.ExternalMessageID)
	if err != nil {
		return IngestResult{}, false, err
	}
	if command.RowsAffected() == 1 {
		return IngestResult{}, false, nil
	}
	var status string
	var encoded []byte
	err = s.pool.QueryRow(ctx, `SELECT status,result FROM gateway_inbox WHERE provider=$1 AND provider_account_id=$2 AND external_message_id=$3`, message.Identity.Provider, message.Identity.ProviderAccountID, message.ExternalMessageID).Scan(&status, &encoded)
	if err != nil {
		return IngestResult{}, false, err
	}
	if status == "completed" {
		var result IngestResult
		if err := json.Unmarshal(encoded, &result); err != nil {
			return IngestResult{}, false, err
		}
		result.Duplicate = true
		return result, true, nil
	}
	if status == "failed" {
		command, err = s.pool.Exec(ctx, `UPDATE gateway_inbox SET status='processing',last_error=NULL,updated_at=now() WHERE provider=$1 AND provider_account_id=$2 AND external_message_id=$3 AND status='failed'`, message.Identity.Provider, message.Identity.ProviderAccountID, message.ExternalMessageID)
		if err != nil {
			return IngestResult{}, false, err
		}
		if command.RowsAffected() == 1 {
			return IngestResult{}, false, nil
		}
	}
	return IngestResult{}, false, ErrDeliveryBusy
}

func (s *PostgresState) CompleteInbound(ctx context.Context, message InboundMessage, result IngestResult, operationErr error) error {
	status, lastError := "completed", ""
	if operationErr != nil {
		status, lastError = "failed", operationErr.Error()
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `UPDATE gateway_inbox SET status=$4,result=$5,last_error=NULLIF($6,''),updated_at=now() WHERE provider=$1 AND provider_account_id=$2 AND external_message_id=$3`, message.Identity.Provider, message.Identity.ProviderAccountID, message.ExternalMessageID, status, encoded, lastError)
	return err
}

func (s *PostgresState) BeginOutbound(ctx context.Context, identity Identity, body string, artifactIDs []string, key string) (string, bool, error) {
	if key == "" || identity.Provider == "" || identity.ProviderAccountID == "" || identity.ExternalChatID == "" {
		return "", false, errors.New("invalid outbound delivery")
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO gateway_deliveries(provider,provider_account_id,external_user_id,external_chat_id,external_thread_id,conversation_mode,idempotency_key,body,artifact_ids,status)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,COALESCE($9::text[],'{}'::text[]),'pending') ON CONFLICT(provider,provider_account_id,idempotency_key) DO NOTHING`, identity.Provider, identity.ProviderAccountID, identity.ExternalUserID, identity.ExternalChatID, identity.ExternalThreadID, identity.ConversationMode, key, body, artifactIDs)
	if err != nil {
		return "", false, err
	}
	var status string
	var providerID *string
	err = s.pool.QueryRow(ctx, `UPDATE gateway_deliveries SET status='sending',attempts=attempts+1,lease_owner='inline',lease_expires_at=now()+interval '30 seconds',updated_at=now()
		WHERE provider=$1 AND provider_account_id=$2 AND idempotency_key=$3 AND (status IN ('pending','failed') OR (status='sending' AND lease_expires_at<now()))
		RETURNING status,provider_delivery_id`, identity.Provider, identity.ProviderAccountID, key).Scan(&status, &providerID)
	if err == nil {
		return "", false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", false, err
	}
	err = s.pool.QueryRow(ctx, `SELECT status,provider_delivery_id FROM gateway_deliveries WHERE provider=$1 AND provider_account_id=$2 AND idempotency_key=$3`, identity.Provider, identity.ProviderAccountID, key).Scan(&status, &providerID)
	if err != nil {
		return "", false, err
	}
	if status == "sent" && providerID != nil {
		return *providerID, true, nil
	}
	return "", false, ErrDeliveryBusy
}

func (s *PostgresState) CompleteOutbound(ctx context.Context, identity Identity, key, deliveryID string, operationErr error) error {
	status, nextAttempt, lastError := "sent", time.Now().UTC(), ""
	if operationErr != nil {
		status, nextAttempt, lastError = "failed", time.Now().UTC().Add(5*time.Second), operationErr.Error()
	}
	_, err := s.pool.Exec(ctx, `UPDATE gateway_deliveries SET status=$4,provider_delivery_id=NULLIF($5,''),next_attempt_at=$6,last_error=NULLIF($7,''),lease_owner=NULL,lease_expires_at=NULL,updated_at=now()
		WHERE provider=$1 AND provider_account_id=$2 AND idempotency_key=$3`, identity.Provider, identity.ProviderAccountID, key, status, deliveryID, nextAttempt, lastError)
	return err
}

type PendingDelivery struct {
	ID          string
	Identity    Identity
	Body        string
	ArtifactIDs []string
	Key         string
	Attempts    int
}

func (s *PostgresState) ClaimOutbound(ctx context.Context, workerID string, lease time.Duration) (PendingDelivery, error) {
	if lease <= 0 {
		lease = 30 * time.Second
	}
	var item PendingDelivery
	err := s.pool.QueryRow(ctx, `WITH candidate AS (
		SELECT id FROM gateway_deliveries WHERE (status IN ('pending','failed') AND next_attempt_at<=now()) OR (status='sending' AND lease_expires_at<now()) ORDER BY next_attempt_at FOR UPDATE SKIP LOCKED LIMIT 1
	) UPDATE gateway_deliveries d SET status='sending',attempts=attempts+1,lease_owner=$1,lease_expires_at=now()+$2::interval,updated_at=now()
	FROM candidate WHERE d.id=candidate.id
	RETURNING d.id::text,d.provider,d.provider_account_id,d.external_user_id,d.external_chat_id,d.external_thread_id,d.conversation_mode,d.body,d.artifact_ids,d.idempotency_key,d.attempts`, workerID, lease.String()).Scan(&item.ID, &item.Identity.Provider, &item.Identity.ProviderAccountID, &item.Identity.ExternalUserID, &item.Identity.ExternalChatID, &item.Identity.ExternalThreadID, &item.Identity.ConversationMode, &item.Body, &item.ArtifactIDs, &item.Key, &item.Attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return PendingDelivery{}, ErrNoPendingDelivery
	}
	return item, err
}

var ErrNoPendingDelivery = errors.New("no pending gateway delivery")

func (s *PostgresState) finishClaimed(ctx context.Context, item PendingDelivery, deliveryID, workerID string, operationErr error) error {
	status, nextAttempt, lastError := "sent", time.Now().UTC(), ""
	if operationErr != nil {
		status, nextAttempt, lastError = "failed", time.Now().UTC().Add(10*time.Second), operationErr.Error()
		if item.Attempts >= 10 {
			status = "unknown"
		}
	}
	command, err := s.pool.Exec(ctx, `UPDATE gateway_deliveries SET status=$4,provider_delivery_id=NULLIF($5,''),next_attempt_at=$6,last_error=NULLIF($7,''),lease_owner=NULL,lease_expires_at=NULL,updated_at=now()
		WHERE id=$1 AND provider=$2 AND provider_account_id=$3 AND lease_owner=$8`, item.ID, item.Identity.Provider, item.Identity.ProviderAccountID, status, deliveryID, nextAttempt, lastError, workerID)
	if err == nil && command.RowsAffected() != 1 {
		return fmt.Errorf("gateway delivery lease lost: %s", item.ID)
	}
	return err
}

// RetryPending drains durable failures. Provider-side idempotency keys make a
// retry safe when a previous network response was lost.
func (s *Service) RetryPending(ctx context.Context, state *PostgresState, workerID string, limit int) (int, error) {
	if limit <= 0 {
		limit = 100
	}
	for processed := 0; processed < limit; processed++ {
		item, err := state.ClaimOutbound(ctx, workerID, 30*time.Second)
		if errors.Is(err, ErrNoPendingDelivery) {
			return processed, nil
		}
		if err != nil {
			return processed, err
		}
		s.mu.Lock()
		route := s.routes[routeKey(item.Identity.Provider, item.Identity.ProviderAccountID)]
		s.mu.Unlock()
		if route.Transport == nil {
			err = errors.New("provider account route not registered")
		} else {
			deliveryID, sendErr := route.Transport.Send(ctx, item.Identity, item.Body, item.ArtifactIDs, item.Key)
			err = sendErr
			if finishErr := state.finishClaimed(context.WithoutCancel(ctx), item, deliveryID, workerID, err); finishErr != nil {
				return processed, finishErr
			}
			continue
		}
		if finishErr := state.finishClaimed(context.WithoutCancel(ctx), item, "", workerID, err); finishErr != nil {
			return processed, finishErr
		}
	}
	return limit, nil
}

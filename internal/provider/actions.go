package provider

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sigaziev/agents-chat-pos/internal/id"
)

type SecretResolver interface {
	Resolve(context.Context, string) ([]byte, error)
}
type Action struct {
	ID, ProviderAccountID, Capability, IdempotencyKey, ArgsHash, Status, ProviderReference string
	Result                                                                                 json.RawMessage
}
type Adapter interface {
	Execute(context.Context, []byte, json.RawMessage, string) (json.RawMessage, string, error)
	Reconcile(context.Context, []byte, string, json.RawMessage) (json.RawMessage, string, bool, error)
}
type ActionStore struct{ pool *pgxpool.Pool }

func NewActionStore(pool *pgxpool.Pool) *ActionStore { return &ActionStore{pool: pool} }
func (s *ActionStore) Begin(ctx context.Context, accountID, capability, key string, args json.RawMessage) (Action, bool, error) {
	if accountID == "" || capability == "" || key == "" {
		return Action{}, false, errors.New("account, capability and idempotency key are required")
	}
	digest := sha256.Sum256(args)
	action := Action{ID: id.New(), ProviderAccountID: accountID, Capability: capability, IdempotencyKey: key, ArgsHash: hex.EncodeToString(digest[:]), Status: "pending"}
	command, err := s.pool.Exec(ctx, `INSERT INTO external_actions(id,provider_account_id,capability_id,external_action_idempotency_key,normalized_args_hash,status) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(provider_account_id,external_action_idempotency_key) DO NOTHING`, action.ID, accountID, capability, key, action.ArgsHash, action.Status)
	if err != nil {
		return Action{}, false, err
	}
	if command.RowsAffected() == 0 {
		existing, err := s.Get(ctx, accountID, key)
		if err != nil {
			return Action{}, false, err
		}
		if existing.ArgsHash != action.ArgsHash {
			return Action{}, false, errors.New("idempotency key reused with different arguments")
		}
		return existing, true, nil
	}
	return action, false, nil
}
func (s *ActionStore) Get(ctx context.Context, accountID, key string) (Action, error) {
	var action Action
	var result []byte
	err := s.pool.QueryRow(ctx, `SELECT id::text,provider_account_id::text,capability_id,external_action_idempotency_key,normalized_args_hash,status,COALESCE(provider_reference,''),result FROM external_actions WHERE provider_account_id=$1 AND external_action_idempotency_key=$2`, accountID, key).Scan(&action.ID, &action.ProviderAccountID, &action.Capability, &action.IdempotencyKey, &action.ArgsHash, &action.Status, &action.ProviderReference, &result)
	if errors.Is(err, pgx.ErrNoRows) {
		return Action{}, errors.New("external action not found")
	}
	action.Result = result
	return action, err
}
func (s *ActionStore) Complete(ctx context.Context, actionID, status, reference string, result json.RawMessage) error {
	command, err := s.pool.Exec(ctx, `UPDATE external_actions SET status=$2,provider_reference=NULLIF($3,''),result=$4,updated_at=now() WHERE id=$1 AND status IN ('pending','unknown_external_state')`, actionID, status, reference, result)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return errors.New("external action is already terminal")
	}
	return nil
}

type Executor struct {
	Store   *ActionStore
	Secrets SecretResolver
}

func (e Executor) Run(ctx context.Context, accountID, credentialRef, capability, key string, args json.RawMessage, adapter Adapter) (json.RawMessage, error) {
	action, duplicate, err := e.Store.Begin(ctx, accountID, capability, key, args)
	if err != nil {
		return nil, err
	}
	if duplicate {
		switch action.Status {
		case "succeeded":
			return action.Result, nil
		case "unknown_external_state":
			secret, err := e.Secrets.Resolve(ctx, credentialRef)
			if err != nil {
				return nil, err
			}
			result, reference, found, err := adapter.Reconcile(ctx, secret, action.ProviderReference, args)
			clear(secret)
			if err != nil {
				return nil, err
			}
			if !found {
				return nil, errors.New("external state remains unknown")
			}
			if err := e.Store.Complete(ctx, action.ID, "succeeded", reference, result); err != nil {
				return nil, err
			}
			return result, nil
		default:
			return nil, errors.New("external action already in progress")
		}
	}
	secret, err := e.Secrets.Resolve(ctx, credentialRef)
	if err != nil {
		return nil, err
	}
	result, reference, err := adapter.Execute(ctx, secret, args, key)
	clear(secret)
	if err != nil {
		_ = e.Store.Complete(ctx, action.ID, "unknown_external_state", reference, nil)
		return nil, err
	}
	if err := e.Store.Complete(ctx, action.ID, "succeeded", reference, result); err != nil {
		return nil, err
	}
	return result, nil
}

package persona

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresStore struct{ pool *pgxpool.Pool }

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore { return &PostgresStore{pool: pool} }

func (s *PostgresStore) PutSpec(spec Spec) error {
	if spec.ID == "" || spec.Version == 0 || spec.Name == "" || spec.Role == "" || spec.Instructions == "" {
		return errors.New("persona ID, version, name, role and instructions are required")
	}
	concurrency := map[string]any{"max_parallel_invocations": spec.MaxParallel, "serialize_by_actor": spec.SerializeByActor}
	_, err := s.pool.Exec(context.Background(), `INSERT INTO agent_specs(id,version,name,role,instructions,tone,model_config,capability_ids,concurrency,memory_policy,risk_policy,metadata)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		ON CONFLICT(id,version) DO UPDATE SET name=EXCLUDED.name,role=EXCLUDED.role,instructions=EXCLUDED.instructions,tone=EXCLUDED.tone,model_config=EXCLUDED.model_config,capability_ids=EXCLUDED.capability_ids,concurrency=EXCLUDED.concurrency,memory_policy=EXCLUDED.memory_policy,risk_policy=EXCLUDED.risk_policy,metadata=EXCLUDED.metadata`, spec.ID, spec.Version, spec.Name, spec.Role, spec.Instructions, spec.Tone, nonNilMap(spec.ModelConfig), nonNilStrings(spec.CapabilityIDs), concurrency, nonNilMap(spec.MemoryPolicy), nonNilMap(spec.RiskPolicy), nonNilMap(spec.Metadata))
	return err
}

func nonNilMap(value map[string]any) map[string]any {
	if value == nil {
		return map[string]any{}
	}
	return value
}

func nonNilStrings(value []string) []string {
	if value == nil {
		return []string{}
	}
	return value
}

func (s *PostgresStore) BindActor(workspaceID, actorID, specID string, version uint32) error {
	_, err := s.pool.Exec(context.Background(), `INSERT INTO agent_instances(workspace_id,actor_id,spec_id,spec_version)
		VALUES($1,$2,$3,$4) ON CONFLICT(workspace_id,actor_id) DO UPDATE SET spec_id=EXCLUDED.spec_id,spec_version=EXCLUDED.spec_version,enabled=true`, workspaceID, actorID, specID, version)
	return err
}

func (s *PostgresStore) GetActor(workspaceID, actorID string) (Actor, error) {
	query := `SELECT i.workspace_id::text,i.actor_id,i.enabled,s.id::text,s.version,s.name,s.role,s.instructions,s.tone,s.capability_ids,s.model_config,s.concurrency,s.memory_policy,s.risk_policy,s.metadata
		FROM agent_instances i JOIN agent_specs s ON (s.id,s.version)=(i.spec_id,i.spec_version) WHERE i.workspace_id=$1 AND i.actor_id=$2`
	return scanActor(s.pool.QueryRow(context.Background(), query, workspaceID, actorID))
}

func (s *PostgresStore) ListActors(workspaceID string) ([]Actor, error) {
	query := `SELECT i.workspace_id::text,i.actor_id,i.enabled,s.id::text,s.version,s.name,s.role,s.instructions,s.tone,s.capability_ids,s.model_config,s.concurrency,s.memory_policy,s.risk_policy,s.metadata
		FROM agent_instances i JOIN agent_specs s ON (s.id,s.version)=(i.spec_id,i.spec_version) WHERE i.workspace_id=$1 ORDER BY i.actor_id`
	rows, err := s.pool.Query(context.Background(), query, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []Actor
	for rows.Next() {
		actor, scanErr := scanActor(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		result = append(result, actor)
	}
	return result, rows.Err()
}

type rowScanner interface{ Scan(...any) error }

func scanActor(row rowScanner) (Actor, error) {
	var actor Actor
	var model, concurrency, memory, risk, metadata []byte
	err := row.Scan(&actor.WorkspaceID, &actor.ActorID, &actor.Enabled, &actor.Spec.ID, &actor.Spec.Version, &actor.Spec.Name, &actor.Spec.Role, &actor.Spec.Instructions, &actor.Spec.Tone, &actor.Spec.CapabilityIDs, &model, &concurrency, &memory, &risk, &metadata)
	if errors.Is(err, pgx.ErrNoRows) {
		return Actor{}, errors.New("persona actor not found")
	}
	if err != nil {
		return Actor{}, err
	}
	_ = json.Unmarshal(model, &actor.Spec.ModelConfig)
	_ = json.Unmarshal(memory, &actor.Spec.MemoryPolicy)
	_ = json.Unmarshal(risk, &actor.Spec.RiskPolicy)
	_ = json.Unmarshal(metadata, &actor.Spec.Metadata)
	var limits struct {
		MaxParallel      uint32 `json:"max_parallel_invocations"`
		SerializeByActor bool   `json:"serialize_by_actor"`
	}
	_ = json.Unmarshal(concurrency, &limits)
	actor.Spec.MaxParallel, actor.Spec.SerializeByActor = limits.MaxParallel, limits.SerializeByActor
	return actor, nil
}

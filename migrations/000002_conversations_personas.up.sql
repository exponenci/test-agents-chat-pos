BEGIN;

ALTER TABLE agent_specs
    ADD COLUMN role text NOT NULL DEFAULT '',
    ADD COLUMN tone text NOT NULL DEFAULT '',
    ADD COLUMN memory_policy jsonb NOT NULL DEFAULT '{}',
    ADD COLUMN risk_policy jsonb NOT NULL DEFAULT '{}',
    ADD COLUMN metadata jsonb NOT NULL DEFAULT '{}';

CREATE TABLE conversation_bindings (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    user_ref text NOT NULL,
    provider text NOT NULL,
    provider_account_id text NOT NULL,
    external_user_id text NOT NULL,
    external_chat_id text NOT NULL,
    external_thread_id text NOT NULL DEFAULT '',
    mode text NOT NULL CHECK (mode IN ('private', 'group')),
    actor_id text NOT NULL,
    enabled boolean NOT NULL DEFAULT true,
    metadata jsonb NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (provider, provider_account_id, external_chat_id, external_thread_id)
);
CREATE INDEX conversation_bindings_workspace_user_idx
    ON conversation_bindings(workspace_id, user_ref, updated_at DESC);

CREATE TABLE delegations (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    run_id uuid NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
    step_id uuid NOT NULL REFERENCES steps(id) ON DELETE CASCADE,
    delegated_by_actor_id text NOT NULL,
    delegated_to_actor_id text NOT NULL,
    objective text NOT NULL,
    status text NOT NULL,
    output_artifact_ids uuid[] NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL DEFAULT now(),
    completed_at timestamptz,
    UNIQUE (run_id, step_id)
);
CREATE INDEX delegations_workspace_actor_idx
    ON delegations(workspace_id, delegated_to_actor_id, created_at DESC);

COMMIT;

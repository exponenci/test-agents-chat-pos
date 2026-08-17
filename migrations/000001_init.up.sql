BEGIN;

CREATE EXTENSION IF NOT EXISTS pgcrypto;
CREATE EXTENSION IF NOT EXISTS vector;

CREATE TABLE users (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    display_name text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE user_identities (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    provider text NOT NULL,
    external_user_id text NOT NULL,
    metadata jsonb NOT NULL DEFAULT '{}',
    UNIQUE (provider, external_user_id)
);

CREATE TABLE workspaces (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text NOT NULL,
    timezone text NOT NULL DEFAULT 'UTC',
    policy_set_id uuid,
    settings jsonb NOT NULL DEFAULT '{}',
    version bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE workspace_members (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, user_id)
);

CREATE TABLE agent_specs (
    id uuid NOT NULL DEFAULT gen_random_uuid(),
    version integer NOT NULL,
    name text NOT NULL,
    instructions text NOT NULL,
    model_config jsonb NOT NULL DEFAULT '{}',
    capability_ids text[] NOT NULL DEFAULT '{}',
    concurrency jsonb NOT NULL DEFAULT '{"max_parallel_invocations":1,"serialize_by_actor":true}',
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id, version)
);

CREATE TABLE agent_instances (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    actor_id text NOT NULL,
    spec_id uuid NOT NULL,
    spec_version integer NOT NULL,
    state jsonb NOT NULL DEFAULT '{}',
    enabled boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (spec_id, spec_version) REFERENCES agent_specs(id, version),
    UNIQUE (workspace_id, actor_id)
);

CREATE TABLE items (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    kind text NOT NULL,
    version bigint NOT NULL DEFAULT 1,
    title text NOT NULL,
    status smallint NOT NULL DEFAULT 1 CHECK (status BETWEEN 1 AND 4),
    body_type text NOT NULL,
    body_proto bytea NOT NULL,
    tag_ids text[] NOT NULL DEFAULT '{}',
    effective_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX items_workspace_timeline_idx ON items(workspace_id, effective_at DESC, created_at DESC);
CREATE INDEX items_workspace_kind_idx ON items(workspace_id, kind);

CREATE TABLE events (
    global_sequence bigserial PRIMARY KEY,
    id uuid UNIQUE NOT NULL DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    aggregate_type text NOT NULL,
    aggregate_id uuid NOT NULL,
    aggregate_version bigint NOT NULL,
    event_type text NOT NULL,
    schema_version integer NOT NULL,
    occurred_at timestamptz NOT NULL,
    recorded_at timestamptz NOT NULL DEFAULT now(),
    produced_by_type text NOT NULL,
    produced_by_id text NOT NULL,
    correlation_id uuid,
    causation_id uuid,
    idempotency_key text,
    payload_type text NOT NULL,
    payload_proto bytea NOT NULL,
    attributes jsonb NOT NULL DEFAULT '{}',
    UNIQUE (aggregate_type, aggregate_id, aggregate_version)
);
CREATE INDEX events_workspace_sequence_idx ON events(workspace_id, global_sequence);
CREATE INDEX events_correlation_idx ON events(workspace_id, correlation_id) WHERE correlation_id IS NOT NULL;
CREATE UNIQUE INDEX events_idempotency_idx ON events(workspace_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL;

CREATE TABLE outbox (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    event_id uuid REFERENCES events(id),
    subject text NOT NULL,
    payload bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    published_at timestamptz,
    attempts integer NOT NULL DEFAULT 0,
    last_error text
);
CREATE INDEX outbox_pending_idx ON outbox(created_at) WHERE published_at IS NULL;

CREATE TABLE runs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    goal text NOT NULL,
    status smallint NOT NULL,
    plan_version bigint NOT NULL DEFAULT 1,
    created_by text NOT NULL,
    policy_set_id uuid,
    command_idempotency_key text NOT NULL,
    blocked_on_run_id uuid REFERENCES runs(id),
    deadline timestamptz,
    metadata jsonb NOT NULL DEFAULT '{}',
    version bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (workspace_id, command_idempotency_key)
);
CREATE INDEX runs_workspace_status_idx ON runs(workspace_id, status, updated_at DESC);

CREATE TABLE steps (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    run_id uuid NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
    name text NOT NULL,
    type text NOT NULL,
    actor_id text NOT NULL,
    required_capability text,
    status smallint NOT NULL,
    input_type text,
    input_proto bytea,
    input_artifact_ids uuid[] NOT NULL DEFAULT '{}',
    output_artifact_ids uuid[] NOT NULL DEFAULT '{}',
    max_attempts integer NOT NULL DEFAULT 1,
    initial_backoff interval NOT NULL DEFAULT interval '1 second',
    max_backoff interval NOT NULL DEFAULT interval '1 minute',
    backoff_multiplier double precision NOT NULL DEFAULT 2,
    timeout interval NOT NULL DEFAULT interval '5 minutes',
    compensation_step_template_id text,
    risk_level smallint NOT NULL DEFAULT 0 CHECK (risk_level BETWEEN 0 AND 4),
    is_pivot boolean NOT NULL DEFAULT false,
    version bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (run_id, name)
);
CREATE INDEX steps_run_status_idx ON steps(run_id, status);

CREATE TABLE step_dependencies (
    step_id uuid NOT NULL REFERENCES steps(id) ON DELETE CASCADE,
    dependency_step_id uuid NOT NULL REFERENCES steps(id) ON DELETE CASCADE,
    PRIMARY KEY (step_id, dependency_step_id),
    CHECK (step_id <> dependency_step_id)
);

CREATE TABLE actor_invocations (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    actor_instance_id uuid NOT NULL REFERENCES agent_instances(id),
    run_id uuid NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
    step_id uuid NOT NULL REFERENCES steps(id) ON DELETE CASCADE,
    status text NOT NULL,
    invocation_idempotency_key text NOT NULL,
    input_type text,
    input_proto bytea,
    artifact_ids uuid[] NOT NULL DEFAULT '{}',
    deadline timestamptz,
    lease_owner text,
    lease_token uuid,
    lease_expires_at timestamptz,
    result_type text,
    result_proto bytea,
    error_code text,
    error_message text,
    version bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (actor_instance_id, invocation_idempotency_key)
);
CREATE INDEX invocations_claim_idx ON actor_invocations(status, created_at);

CREATE TABLE step_attempts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    run_id uuid NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
    step_id uuid NOT NULL REFERENCES steps(id) ON DELETE CASCADE,
    attempt_number integer NOT NULL,
    invocation_id uuid REFERENCES actor_invocations(id),
    worker_id text,
    status text NOT NULL,
    idempotency_key text NOT NULL,
    started_at timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz,
    error_code text,
    error_message text,
    UNIQUE (step_id, attempt_number),
    UNIQUE (idempotency_key)
);

CREATE TABLE capabilities (
    id text NOT NULL,
    version text NOT NULL,
    name text NOT NULL,
    status smallint NOT NULL,
    mcp_binding jsonb NOT NULL,
    required_permissions text[] NOT NULL DEFAULT '{}',
    risk_level smallint NOT NULL CHECK (risk_level BETWEEN 0 AND 4),
    schema_digest text NOT NULL,
    source text NOT NULL,
    metadata jsonb NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id, version)
);

CREATE TABLE workspace_capability_bindings (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    capability_id text NOT NULL,
    capability_version text NOT NULL,
    enabled boolean NOT NULL DEFAULT true,
    configuration jsonb NOT NULL DEFAULT '{}',
    PRIMARY KEY (workspace_id, capability_id),
    FOREIGN KEY (capability_id, capability_version) REFERENCES capabilities(id, version)
);

CREATE TABLE policy_sets (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name text NOT NULL,
    version bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE workspaces ADD CONSTRAINT workspaces_policy_fk FOREIGN KEY (policy_set_id) REFERENCES policy_sets(id);
ALTER TABLE runs ADD CONSTRAINT runs_policy_fk FOREIGN KEY (policy_set_id) REFERENCES policy_sets(id);

CREATE TABLE policy_rules (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    policy_set_id uuid NOT NULL REFERENCES policy_sets(id) ON DELETE CASCADE,
    actor_pattern text NOT NULL,
    capability_pattern text NOT NULL,
    action_pattern text NOT NULL,
    effect smallint NOT NULL CHECK (effect BETWEEN 1 AND 3),
    max_risk_level smallint NOT NULL CHECK (max_risk_level BETWEEN 0 AND 4),
    constraints jsonb NOT NULL DEFAULT '{}'
);

CREATE TABLE approvals (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    run_id uuid NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
    step_id uuid NOT NULL REFERENCES steps(id) ON DELETE CASCADE,
    actor_id text NOT NULL,
    tool_name text NOT NULL,
    normalized_args_hash text NOT NULL,
    risk_level smallint NOT NULL,
    token_hash text UNIQUE NOT NULL,
    status text NOT NULL DEFAULT 'pending',
    expires_at timestamptz NOT NULL,
    approved_by uuid REFERENCES users(id),
    approved_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE artifacts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    run_id uuid REFERENCES runs(id) ON DELETE SET NULL,
    step_id uuid REFERENCES steps(id) ON DELETE SET NULL,
    kind text NOT NULL,
    media_type text NOT NULL,
    storage_uri text NOT NULL,
    sha256 text NOT NULL,
    size_bytes bigint NOT NULL,
    created_by_actor_id text NOT NULL,
    metadata jsonb NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (workspace_id, sha256)
);

CREATE TABLE memory_records (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    kind smallint NOT NULL,
    subject text NOT NULL,
    content text NOT NULL,
    confidence real NOT NULL CHECK (confidence BETWEEN 0 AND 1),
    valid_from timestamptz,
    valid_until timestamptz,
    last_confirmed_at timestamptz,
    provenance jsonb NOT NULL,
    attributes jsonb NOT NULL DEFAULT '{}',
    embedding_model text,
    embedding_version integer,
    embedding vector,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX memory_workspace_kind_idx ON memory_records(workspace_id, kind);
CREATE INDEX memory_attributes_idx ON memory_records USING gin(attributes);
CREATE INDEX memory_text_idx ON memory_records USING gin(to_tsvector('simple', subject || ' ' || content));

CREATE TABLE schedules (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    trigger_type text NOT NULL,
    expression text NOT NULL,
    timezone text NOT NULL,
    command_type text NOT NULL,
    command_proto bytea NOT NULL,
    enabled boolean NOT NULL DEFAULT true,
    next_fire_at timestamptz,
    last_fire_at timestamptz,
    version bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX schedules_due_idx ON schedules(next_fire_at) WHERE enabled;

CREATE TABLE provider_accounts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    provider text NOT NULL,
    external_account_id text,
    credential_ref text NOT NULL,
    status text NOT NULL,
    metadata jsonb NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (workspace_id, provider, external_account_id)
);

CREATE TABLE external_actions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    provider_account_id uuid NOT NULL REFERENCES provider_accounts(id) ON DELETE CASCADE,
    capability_id text NOT NULL,
    external_action_idempotency_key text NOT NULL,
    normalized_args_hash text NOT NULL,
    status text NOT NULL,
    provider_reference text,
    result jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (provider_account_id, external_action_idempotency_key)
);

CREATE TABLE inbox_deduplication (
    consumer text NOT NULL,
    message_id text NOT NULL,
    processed_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (consumer, message_id)
);

COMMIT;

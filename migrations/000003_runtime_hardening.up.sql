BEGIN;

ALTER TABLE schedules
    ADD COLUMN repeat_interval interval,
    ADD COLUMN lease_owner text,
    ADD COLUMN lease_expires_at timestamptz,
    ADD COLUMN last_error text,
    ADD COLUMN command_idempotency_key text;
UPDATE schedules SET command_idempotency_key=id::text WHERE command_idempotency_key IS NULL;
ALTER TABLE schedules ALTER COLUMN command_idempotency_key SET NOT NULL;
CREATE UNIQUE INDEX schedules_command_idempotency_idx ON schedules(workspace_id, command_idempotency_key);

ALTER TABLE actor_invocations
    ADD COLUMN result_artifact_ids uuid[] NOT NULL DEFAULT '{}',
    ADD COLUMN result_retryable boolean NOT NULL DEFAULT false,
    ADD COLUMN result_unknown_effect boolean NOT NULL DEFAULT false,
    ADD COLUMN result_capability_gap text,
    ADD COLUMN result_dispatched_at timestamptz;
CREATE INDEX actor_invocations_undispatched_idx
    ON actor_invocations(updated_at)
    WHERE status IN ('succeeded', 'failed', 'blocked') AND result_dispatched_at IS NULL;

CREATE TABLE gateway_inbox (
    provider text NOT NULL,
    provider_account_id text NOT NULL,
    external_message_id text NOT NULL,
    status text NOT NULL CHECK (status IN ('processing', 'completed', 'failed')),
    result jsonb,
    last_error text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (provider, provider_account_id, external_message_id)
);

CREATE TABLE gateway_deliveries (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    provider text NOT NULL,
    provider_account_id text NOT NULL,
    external_user_id text NOT NULL DEFAULT '',
    external_chat_id text NOT NULL,
    external_thread_id text NOT NULL DEFAULT '',
    conversation_mode text NOT NULL DEFAULT 'private',
    idempotency_key text NOT NULL,
    body text NOT NULL,
    artifact_ids text[] NOT NULL DEFAULT '{}',
    status text NOT NULL CHECK (status IN ('pending', 'sending', 'sent', 'failed', 'unknown')),
    provider_delivery_id text,
    attempts integer NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    lease_owner text,
    lease_expires_at timestamptz,
    last_error text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (provider, provider_account_id, idempotency_key)
);
CREATE INDEX gateway_deliveries_pending_idx
    ON gateway_deliveries(next_attempt_at)
    WHERE status IN ('pending', 'failed');

CREATE TABLE conversation_messages (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    provider text NOT NULL,
    provider_account_id text NOT NULL,
    external_chat_id text NOT NULL,
    external_thread_id text NOT NULL DEFAULT '',
    actor_id text NOT NULL,
    direction text NOT NULL CHECK (direction IN ('inbound', 'outbound')),
    external_message_id text,
    body text NOT NULL,
    metadata jsonb NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX conversation_messages_context_idx
    ON conversation_messages(workspace_id, provider, provider_account_id, external_chat_id, external_thread_id, created_at DESC);

CREATE TABLE audit_log (
    sequence bigserial PRIMARY KEY,
    workspace_id uuid,
    principal_type text NOT NULL,
    principal_id text NOT NULL,
    action text NOT NULL,
    resource_type text NOT NULL,
    resource_id text NOT NULL,
    outcome text NOT NULL,
    details jsonb NOT NULL DEFAULT '{}',
    occurred_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX audit_log_workspace_time_idx ON audit_log(workspace_id, occurred_at DESC);

CREATE TABLE capability_releases (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    capability_id text NOT NULL,
    version text NOT NULL,
    source_artifact_id uuid REFERENCES artifacts(id),
    state text NOT NULL CHECK (state IN ('proposed', 'building', 'tested', 'approved', 'deploying', 'active', 'failed', 'rolled_back')),
    previous_version text,
    approval_id uuid REFERENCES approvals(id),
    health_result jsonb,
    last_error text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (workspace_id, capability_id, version)
);

COMMIT;

BEGIN;
DROP TABLE IF EXISTS capability_releases;
DROP TABLE IF EXISTS audit_log;
DROP TABLE IF EXISTS conversation_messages;
DROP TABLE IF EXISTS gateway_deliveries;
DROP TABLE IF EXISTS gateway_inbox;
DROP INDEX IF EXISTS actor_invocations_undispatched_idx;
ALTER TABLE actor_invocations
    DROP COLUMN IF EXISTS result_dispatched_at,
    DROP COLUMN IF EXISTS result_capability_gap,
    DROP COLUMN IF EXISTS result_unknown_effect,
    DROP COLUMN IF EXISTS result_retryable,
    DROP COLUMN IF EXISTS result_artifact_ids;
ALTER TABLE schedules
    DROP COLUMN IF EXISTS command_idempotency_key,
    DROP COLUMN IF EXISTS last_error,
    DROP COLUMN IF EXISTS lease_expires_at,
    DROP COLUMN IF EXISTS lease_owner,
    DROP COLUMN IF EXISTS repeat_interval;
COMMIT;

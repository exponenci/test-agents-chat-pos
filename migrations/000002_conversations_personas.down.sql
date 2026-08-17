BEGIN;
DROP TABLE IF EXISTS delegations, conversation_bindings;
ALTER TABLE agent_specs
    DROP COLUMN IF EXISTS metadata,
    DROP COLUMN IF EXISTS risk_policy,
    DROP COLUMN IF EXISTS memory_policy,
    DROP COLUMN IF EXISTS tone,
    DROP COLUMN IF EXISTS role;
COMMIT;

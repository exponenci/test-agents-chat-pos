BEGIN;
DROP TABLE IF EXISTS inbox_deduplication, external_actions, provider_accounts,
    schedules, memory_records, artifacts, approvals, policy_rules,
    workspace_capability_bindings, capabilities, step_attempts,
    actor_invocations, step_dependencies, steps, runs, outbox, events, items,
    agent_instances, agent_specs, workspace_members, policy_sets, workspaces,
    user_identities, users CASCADE;
COMMIT;

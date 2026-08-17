# Database migrations

`000001_init.up.sql` creates the initial PostgreSQL 17 schema and enables `pgcrypto` and `vector`. It covers identities/workspaces, agents, items, events/outbox, workflow DAGs and attempts, invocations, capabilities, policy/approvals, artifacts, memory, schedules, provider accounts/actions, and inbound deduplication.

`000002_conversations_personas.up.sql` adds explicit persona policy fields, durable Telegram/chat/thread bindings, and delegation attribution. Its down migration removes those additions.

`000003_runtime_hardening.up.sql` adds restart-safe Gateway inbox/outbox delivery, conversation history, audit records, recurring scheduler leases/idempotency, durable invocation-result dispatch, and resumable capability releases.

Down migrations are destructive rollbacks. Review them before use; rollback removes the corresponding POS data.

## Policy

- Treat an applied migration as immutable.
- Add ordered `NNNNNN_description.up.sql` and `.down.sql` files for changes.
- Keep up/down changes reviewable and document irreversible data transformations.
- Include `workspace_id` in tenant-scoped access paths and uniqueness constraints.
- Enforce correctness in SQL as well as Go: foreign keys, optimistic versions, idempotency, approval expiry/use, and lease ownership.
- Test transaction and concurrency semantics against PostgreSQL, not only an in-memory adapter.

`make migrate` applies all current up files and is intended for a fresh external database. Compose mounts all three into `/docker-entrypoint-initdb.d`; PostgreSQL executes them only on first initialization of the volume. Upgrade an existing database by applying only the migrations newer than its current version. A production migration runner and schema-version table are not implemented yet.

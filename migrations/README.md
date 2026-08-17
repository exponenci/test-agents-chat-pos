# Database migrations

`000001_init.up.sql` creates the initial PostgreSQL 17 schema and enables `pgcrypto` and `vector`. It covers identities/workspaces, agents, items, events/outbox, workflow DAGs and attempts, invocations, capabilities, policy/approvals, artifacts, memory, schedules, provider accounts/actions, and inbound deduplication.

`000001_init.down.sql` is the destructive rollback for that initial schema. Review it before use; rollback removes POS data.

## Policy

- Treat an applied migration as immutable.
- Add ordered `NNNNNN_description.up.sql` and `.down.sql` files for changes.
- Keep up/down changes reviewable and document irreversible data transformations.
- Include `workspace_id` in tenant-scoped access paths and uniqueness constraints.
- Enforce correctness in SQL as well as Go: foreign keys, optimistic versions, idempotency, approval expiry/use, and lease ownership.
- Test transaction and concurrency semantics against PostgreSQL, not only an in-memory adapter.

`make migrate` applies only the initial up file and is intended for a fresh external database. The Compose service also mounts that migration into `/docker-entrypoint-initdb.d`; PostgreSQL executes it only on first initialization of the volume. A production migration runner is not implemented yet.

# Integration tests

Infrastructure-backed tests live in `test/integration` behind the `integration` build tag.

```bash
export POS_TEST_DATABASE_URL='postgres://pos:pos@localhost:5432/pos?sslmode=disable'
export POS_TEST_NATS_URL='nats://localhost:4222'
go test -tags=integration ./test/integration -v
```

The current suite verifies:

- PostgreSQL invocation lease fencing: a stale worker cannot commit after lease expiry and reclaim.
- JetStream at-least-once behavior: an unacknowledged job is redelivered.
- PostgreSQL conversation identity and versioned persona/actor persistence.

Tests skip independently when their dependency variable is missing. Read the output: a passing package with skipped tests is a compile check, not durable-path verification. Tests may seed records in the configured database; use an isolated development/test database, never production.

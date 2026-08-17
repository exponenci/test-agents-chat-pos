# Development

## Prerequisites

- Go 1.25 or newer.
- Buf CLI.
- Docker with Compose for PostgreSQL, NATS JetStream, and MinIO integration work.
- `psql` when applying the migration through `make migrate`.

Install the pinned Go code-generation plugins with `make tools`. Ensure the Go bin directory is on `PATH` before running `make generate`.

## Common workflow

```bash
make lint
make generate
make build
make test
make vet
make demo
git diff --check
```

`make generate` replaces generated output because `buf.gen.yaml` sets `clean: true`. Review both schema and generated changes. A generation-only diff after a clean regeneration indicates committed bindings were stale.

## Local infrastructure

```bash
cp .env.example .env
docker compose --env-file .env -f deploy/compose/docker-compose.yml up -d
```

Compose exposes PostgreSQL on `5432`, NATS on `4222` (monitoring on `8222`), and MinIO on `9000` (console on `9001`). The initial SQL migration is mounted into PostgreSQL and runs only when its volume is first created.

To apply the initial schema to another fresh database:

```bash
POS_DATABASE_URL='postgres://...' make migrate
```

The repository does not yet contain a migration runner or schema-version table. Do not use `make migrate` as an upgrade mechanism for an already initialized database.

## Test layers

- `go test ./...` runs deterministic package tests. The integration package is excluded by its build tag.
- `go test -race ./...` checks in-memory concurrency paths.
- `go test -tags=integration ./test/integration -v` enables infrastructure tests.

For the integration suite:

```bash
export POS_TEST_DATABASE_URL='postgres://pos:pos@localhost:5432/pos?sslmode=disable'
export POS_TEST_NATS_URL='nats://localhost:4222'
make integration
```

The PostgreSQL lease test skips without `POS_TEST_DATABASE_URL`; the JetStream redelivery test skips without `POS_TEST_NATS_URL`. A green run with both unset proves only that the integration package compiles.

## Changing an API

1. Edit a schema below `api/pos/<domain>/v1/`.
2. Preserve existing field numbers and reserve removed fields/names.
3. Run `buf lint` and, when a `main` baseline exists, `buf breaking --against '.git#branch=main'`.
4. Run `make generate`.
5. Implement or update the ConnectRPC adapter; contracts alone are not served.
6. Add an adapter round-trip or domain regression test.

Generated files under `gen/go/` are reviewed and committed, but never edited by hand.

## Changing persistence

Add the next ordered `NNNNNN_description.up.sql` and matching `.down.sql`. Do not modify a migration that may have been applied. Preserve workspace scoping, foreign keys, optimistic versions, idempotency uniqueness, and lease fencing in both SQL and repository code. Add infrastructure-backed tests for concurrency or transaction behavior.

## Adding a capability

1. Give the capability a stable ID and semantic version.
2. Define its risk level and policy action before registering it.
3. Bind it to a local or remote MCP tool; do not call provider SDKs from an actor directly.
4. Forward a stable idempotency key through MCP and into external action persistence.
5. Return large results as artifacts rather than embedding them in events or prompts.
6. Test policy denial/approval, retry classification, duplicate execution, and unknown external state.

## Adding a service

Put executable composition in `cmd/<service>/` and reusable behavior in the relevant `internal/<domain>/` package. Expose `/healthz`; expose dependency-aware readiness for durable services. Handle `SIGINT`/`SIGTERM` with a bounded shutdown. Document its address, required environment variables, dependencies, and recovery behavior.

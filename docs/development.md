# Development

## Prerequisites

- Go 1.25 or newer.
- Buf CLI.
- Docker Compose for the complete durable local stack.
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
make compose-up
make smoke
```

Each `make smoke` invocation uses a unique inbound message and chat ID, waits for the matching successful routine checklist, and fails immediately on a matching Run failure. Set `POS_SMOKE_MESSAGE_ID` only when intentionally reproducing an idempotency or deduplication scenario.

Compose exposes PostgreSQL on `5432`, NATS on `4222` (monitoring on `8222`), MinIO on `9000` (console on `9001`), application health ports `8080`–`8083`, and reference integrations on `8085`. The initial SQL migrations run only when the PostgreSQL volume is first created; bootstrap then creates the Moscow-timezone workspace and five persona bindings.

To apply the initial schema to another fresh database:

```bash
POS_DATABASE_URL='postgres://...' make migrate
```

The repository does not yet contain a migration runner or schema-version table. Do not use `make migrate` as an upgrade mechanism for an already initialized database.

For a fresh database, `make migrate` applies `000001`, `000002`, and `000003`. Then run `make bootstrap` to create the configured workspace and versioned persona/actor records. For an existing database, apply only its missing migrations in order before bootstrapping.

The default stack requires no provider or model tokens. Its dev Gateway exposes five separate bot accounts (`chief`, `finance`, `routine`, `therapist`, `developer`) over HTTP, while the integration MCP server returns explicit mock results. Model settings are optional; without them deterministic personas and planners still exercise the complete durable path.

Example request:

```bash
curl -X POST http://localhost:8081/dev/messages/finance \
  -H 'Content-Type: application/json' \
  --data '{"message_id":"example-1","chat_id":"local","mode":"private","text":"Покажи котировки акций"}'
curl http://localhost:8081/dev/outbox
```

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

Remote bindings use `POS_MCP_BINDINGS_JSON`. Put an environment-variable name in `token_env`, not a token value. Core reads only capability metadata for planning and policy; workers resolve the named credential and execute the remote MCP call.

## Adding a service

Put executable composition in `cmd/<service>/` and reusable behavior in the relevant `internal/<domain>/` package. Expose `/healthz`; expose dependency-aware readiness for durable services. Handle `SIGINT`/`SIGTERM` with a bounded shutdown. Document its address, required environment variables, dependencies, and recovery behavior.

## Adding a Telegram persona

Add its stable ID to `POS_TELEGRAM_BOT_IDS`, map it to an actor with `POS_TELEGRAM_BOT_<ID>_ACTOR_ID`, and add that actor to `POS_ACTOR_IDS`. Supply an independent token and webhook secret through the corresponding `TELEGRAM_BOT_<ID>_*` variables. No code change is required. See [`telegram.md`](telegram.md) for naming and webhook rules.

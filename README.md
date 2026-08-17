# Agents Chat POS

POS is a Go prototype of a durable multi-agent workspace runtime based on [`deep-research-report.md`](deep-research-report.md). It separates deterministic workflow coordination from nondeterministic planning and specialist actor execution.

## Current status

The repository contains the core domain model and durable adapters, but it is not yet a production-ready deployment. The distinction matters:

| Area | Current state |
|---|---|
| Workflow engine | Implemented and unit-tested: DAG validation, retries, optimistic versions, idempotent starts, approvals, cancellation, resume, replan, and recovery |
| Local executable slice | `cmd/core` supports in-memory development and durable PostgreSQL control-plane modes; `cmd/demo` remains token-free |
| Durable adapters | PostgreSQL workflow/invocation/event/memory/scheduler/policy/provider stores, JetStream, and S3-compatible artifacts are implemented |
| Durable verification | Lease fencing and JetStream redelivery have infrastructure-backed integration tests |
| Durable composition | `cmd/core`, `cmd/worker`, `cmd/runtime`, and `cmd/gateway` are wired with leases, restart recovery, durable result dispatch, delivery retries, and dependency health |
| API surface | All intended contracts are defined; only Workflow command/query handlers are currently implemented and exposed by `cmd/core` |
| Gateway | Separate Telegram persona bots, durable inbound/outbound idempotency, retry queue, webhook verification/rate limiting, private/group/topic routing, allowlists, and audit logging |
| Worker | PostgreSQL lease claims/heartbeats, S3 artifacts, model personas, scoped memory, remote MCP routing, and Gateway callbacks are composed |
| Personas/delegation | Versioned persona specs, private/shared memory rules, attributed specialist opinions, and model-backed synthesis are implemented; deterministic fallback works without tokens |
| LLM/providers | OpenAI-compatible persona execution and optional schema-validated LLM planning are wired; remote MCP credentials are resolved from named environment variables |
| Token-free providers | Reference MCP server covers mock Calendar, Gmail, browser research/cart, booking, quotes, portfolio, and idempotent sandbox orders; results are explicitly non-live |
| Proactive routines | Idempotent one-shot/recurring schedules are claimed with leases and create real workflow runs with the original chat route |
| Self-evolution | Capability development plans plus resumable release records, confined build/test/vet sandbox, approval gate, deploy health check, and rollback interfaces are implemented |
| Remaining deployment work | Supply credentials/live MCP endpoints, deploy the provided Yandex API Gateway edge and backend, and operate TLS/HA/monitoring/backups for production |

## Quick start without credentials

Prerequisites: Go 1.25 or newer and Buf. `make tools` installs pinned `protoc-gen-go` and `protoc-gen-connect-go` binaries into your Go bin directory.

```bash
make tools
make generate
make test
make demo
```

The demo runs a three-step morning routine through Coordinator → Actor Runtime → MCP capability → Artifact and exits only when the Run succeeds.

To build and start the complete token-free durable stack:

```bash
cp .env.example .env
make compose-up
make smoke
```

The Compose stack creates a fresh database from the ordered migrations. See [`docs/development.md`](docs/development.md) for tool setup and tests, and [`docs/operations.md`](docs/operations.md) before running services against persistent infrastructure.

After migrations, create the configured workspace and versioned persona bindings:

```bash
make bootstrap
```

## Executables

| Command | Default address | Responsibility |
|---|---:|---|
| `go run ./cmd/core` | `:8080` | Workflow ConnectRPC control plane; memory or durable mode |
| `go run ./cmd/gateway` | `:8081` | Multi-bot Telegram webhooks (`/telegram/webhook/<bot-id>`) and calls to core |
| `go run ./cmd/runtime` | `:8082` | PostgreSQL outbox flush, proactive schedule dispatch, dependency health |
| `go run ./cmd/worker` | `:8083` | Durable persona invocation worker and health endpoint |
| `go run ./cmd/mcp` | `:8084` | Stateless MCP test capability (`test.echo`) |
| `go run ./cmd/integrations` | `:8085` | Token-free reference Calendar/Gmail/browser/TBank MCP contracts |
| `go run ./cmd/demo` | — | Token-free morning-routine scenario |
| `go run ./cmd/bootstrap` | — | Create/update the local workspace, persona specs, and actor bindings in PostgreSQL |
| `go run ./cmd/telegram-admin` | — | Verify configured bots and register public HTTPS webhooks |

Override core/Gateway/runtime with their process-local `POS_HTTP_ADDR`; the worker uses `POS_WORKER_HTTP_ADDR`.

## Contracts and generated code

`api/` is authoritative. Generated Go bindings under `gen/go/` are committed so a clean checkout can build without generation-time network access. Generation uses the versions pinned in `Makefile`; CI regenerates bindings and rejects drift. Never edit generated files directly.

## Verification

```bash
buf lint
buf breaking --against '.git#branch=main'
buf generate
go test ./...
go test -race ./...
go vet ./...
go test -tags=integration ./test/integration -v
```

Integration tests use `POS_TEST_DATABASE_URL` and `POS_TEST_NATS_URL`; each dependency-specific test skips when its variable is absent.

## Documentation

- [`docs/architecture.md`](docs/architecture.md) — runtime flow, state ownership, package map, and architectural invariants.
- [`docs/development.md`](docs/development.md) — local setup, commands, generation, testing, and change recipes.
- [`docs/operations.md`](docs/operations.md) — configuration, startup, health, recovery, and production hardening.
- [`docs/telegram.md`](docs/telegram.md) — multiple bot personas, naming, configuration, and webhook routing.
- [`api/README.md`](api/README.md) — contract ownership and compatibility rules.
- [`migrations/README.md`](migrations/README.md) — schema and migration policy.
- [`deploy/README.md`](deploy/README.md) — local Compose topology.
- [`test/README.md`](test/README.md) — test layers and infrastructure requirements.
- [`docs/adr/README.md`](docs/adr/README.md) — accepted architecture decisions.

Real tokens belong only in the process environment or deployment secret manager. They must never appear in contracts, prompts, artifacts, logs, capability metadata, or committed files.

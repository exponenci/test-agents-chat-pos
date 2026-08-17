# Agents Chat POS

POS is a Go prototype of a durable multi-agent workspace runtime based on [`deep-research-report.md`](deep-research-report.md). It separates deterministic workflow coordination from nondeterministic planning and specialist actor execution.

## Current status

The repository contains the core domain model and durable adapters, but it is not yet a production-ready deployment. The distinction matters:

| Area | Current state |
|---|---|
| Workflow engine | Implemented and unit-tested: DAG validation, retries, optimistic versions, idempotent starts, approvals, cancellation, resume, replan, and recovery |
| Local executable slice | `cmd/core` and `cmd/demo` compose in-memory repositories, actors, MCP tools, policy, and artifacts |
| Durable adapters | PostgreSQL workflow/invocation/event/memory/scheduler/policy/provider stores, JetStream, and S3-compatible artifacts are implemented |
| Durable verification | Lease fencing and JetStream redelivery have infrastructure-backed integration tests |
| Production composition | Not complete: durable adapters are not yet wired into one deployable core/worker topology |
| API surface | All intended contracts are defined; only Workflow command/query handlers are currently implemented and exposed by `cmd/core` |
| Gateway | Telegram webhook ingestion and outbound adapter exist; local identity resolution is static and production account binding is pending |
| Worker | `cmd/worker` currently exposes lifecycle endpoints only; durable invocation consumption/execution is pending |
| LLM/providers | Planner interface, validated LLM planner, provider action idempotency, and secret-reference boundaries exist; concrete provider/model integrations require user-supplied credentials and wiring |
| Self-evolution | Development-plan and approval model exist; sandbox build/security/deployment controller is not yet operationally wired |

## Quick start without credentials

Prerequisites: Go 1.25 or newer and Buf. `make tools` installs pinned `protoc-gen-go` and `protoc-gen-connect-go` binaries into your Go bin directory.

```bash
make tools
make generate
make test
make demo
```

The demo runs a three-step morning routine through Coordinator → Actor Runtime → MCP capability → Artifact and exits only when the Run succeeds.

To start local infrastructure:

```bash
cp .env.example .env
docker compose -f deploy/compose/docker-compose.yml up -d
```

The Compose stack creates a fresh database from the initial migration. See [`docs/development.md`](docs/development.md) for tool setup and tests, and [`docs/operations.md`](docs/operations.md) before running services against persistent infrastructure.

## Executables

| Command | Default address | Responsibility |
|---|---:|---|
| `go run ./cmd/core` | `:8080` | In-memory Workflow ConnectRPC API and local actor loop |
| `go run ./cmd/gateway` | `:8081` | Telegram webhook (`/telegram/webhook`) and calls to core |
| `go run ./cmd/runtime` | `:8082` | PostgreSQL outbox flush, due-schedule enqueue, dependency health |
| `go run ./cmd/worker` | `:8080` | Placeholder worker process with health/readiness/version endpoints |
| `go run ./cmd/mcp` | `:8084` | Stateless MCP test capability (`test.echo`) |
| `go run ./cmd/demo` | — | Token-free morning-routine scenario |

Override a process address with `POS_HTTP_ADDR`. Do not start `core` and `worker` on their shared default port at the same time.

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
- [`api/README.md`](api/README.md) — contract ownership and compatibility rules.
- [`migrations/README.md`](migrations/README.md) — schema and migration policy.
- [`deploy/README.md`](deploy/README.md) — local Compose topology.
- [`test/README.md`](test/README.md) — test layers and infrastructure requirements.
- [`docs/adr/README.md`](docs/adr/README.md) — accepted architecture decisions.

Real tokens belong only in the process environment or deployment secret manager. They must never appear in contracts, prompts, artifacts, logs, capability metadata, or committed files.

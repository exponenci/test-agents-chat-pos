# Repository Guidelines

## Project Status and Sources of Truth

Agents Chat POS is an implemented Go prototype of a durable multi-agent workspace runtime. It is no longer a specification-only repository.

- `deep-research-report.md` is the normative product and architecture RFC.
- `docs/architecture.md` describes the architecture actually represented by the code.
- `README.md` is the entry point and contains the current implementation-status matrix.
- Protobuf files under `api/` are the authoritative wire contracts.
- PostgreSQL migrations under `migrations/` are the authoritative durable schema.

When the RFC and implementation differ, do not silently claim the RFC ambition is complete. Document the gap or implement it with tests.

## Architecture Invariants

- The persisted `workflow.Coordinator`, not an LLM, owns Run and Step state transitions.
- PostgreSQL is authoritative in a durable deployment. In-memory stores are for unit tests, demos, and local composition only.
- Commit domain state and an outbox record atomically before publishing asynchronous work.
- JetStream delivery is at least once. Every command, invocation, and external action must be idempotent in its workspace scope.
- A worker that has lost its PostgreSQL lease must not commit a result.
- Actors may request registered capabilities only through MCP. They must not receive raw database, broker, or provider credentials.
- User-visible provider accounts are first-class identities. A Telegram bot route maps one bot account to one durable actor; never collapse all personas into a provider-wide singleton.
- Policy evaluation is deterministic and fails closed. A deny wins; R4 actions require an approval bound to the exact normalized action digest.
- Every domain lookup and uniqueness constraint that can cross tenants must include `workspace_id`.
- Large outputs belong in object storage; domain records carry artifact references and SHA-256 metadata.
- Events are immutable history alongside mutable projections. This is not full event sourcing.

## Repository Layout

- `cmd/core/` — ConnectRPC workflow control plane; `POS_CORE_MODE=durable` selects PostgreSQL.
- `cmd/bootstrap/` — idempotent local workspace/persona bootstrap against migrated PostgreSQL.
- `cmd/gateway/` — Telegram webhook adapter and workflow client.
- `cmd/runtime/` — PostgreSQL outbox and lease-based proactive-schedule dispatcher.
- `cmd/worker/` — durable invocation claims, persona/model execution, memory, MCP routing, artifacts, callbacks, and health.
- `cmd/telegram-admin/` — verifies Telegram bot identities and registers their HTTPS webhooks.
- `cmd/mcp/` — stateless MCP test server.
- `cmd/integrations/` — token-free reference MCP contracts for Calendar, Gmail, browser/shopping, booking, and broker sandbox capabilities.
- `cmd/demo/` — token-free executable end-to-end scenario.
- `internal/` — private packages organized by bounded context; see `docs/architecture.md` for the package map.
- `api/` — versioned Protobuf schemas.
- `gen/go/` — committed generated Protobuf and ConnectRPC Go bindings.
- `migrations/` — ordered PostgreSQL up/down migrations.
- `deploy/compose/` — complete token-free local stack, including every POS process and its dependencies.
- `deploy/yandex-cloud/` — API Gateway webhook-edge template and Yandex Cloud deployment notes.
- `test/integration/` — tests requiring real infrastructure and the `integration` build tag.
- `docs/` — architecture, development, operations, and ADR documentation.

## Build and Development Commands

Keep these commands working:

- `make tools` — install the pinned Protobuf Go plugins; Buf itself must already be installed.
- `make generate` — regenerate `gen/go/` from `api/`.
- `make lint` — lint Protobuf contracts.
- `make build` — compile all Go packages.
- `make test` — run deterministic unit tests.
- `make integration` — run real PostgreSQL/JetStream tests when `POS_TEST_*` variables are set.
- `make vet` — run Go static checks.
- `make demo` — execute the in-memory morning-routine scenario.
- `make bootstrap` — create/update the configured workspace and persona actor bindings.
- `make compose-up` / `make compose-down` — build and manage the complete local stack.
- `make compose-local-telegram-up` / `make compose-local-telegram-down` — run real Telegram bots locally through long polling, with no public webhook edge.
- `make compose-local-telegram-logs` — follow logs for the local real-Telegram stack.
- `make compose-cloud-up` / `make compose-cloud-down` — build and manage the VM-ready cloud stack using `.env` secrets; only the Telegram Gateway port is exposed.
- `make compose-cloud-logs` — follow logs for the VM-ready cloud stack.
- `make smoke` — send a routine request through the dev multi-bot Gateway and wait for its outbound result.
- `make migrate` — apply all ordered schemas to `POS_DATABASE_URL`; intended for a fresh database.
- `make telegram-webhooks` — verify and register all configured Telegram bot webhooks.

Before handing off a code change, normally run `buf lint`, `go test ./...`, `go vet ./...`, and `git diff --check`. Run `go test -race ./...` for concurrency-sensitive changes and integration tests for PostgreSQL, leases, outbox, or JetStream behavior.

## Generated Code and API Changes

Generated Go bindings are intentionally committed so a clean checkout builds without generation-time network access. Never edit `gen/go/` by hand.

For an API change:

1. Edit a versioned schema under `api/`.
2. Do not reuse or renumber published field numbers; reserve removed fields.
3. Run `buf lint` and `buf breaking --against '.git#branch=main'` when a baseline branch exists.
4. Run `make generate` with the pinned plugins.
5. Commit the schema and matching generated diff together.

Adding a Protobuf service does not make it reachable. Add and test its ConnectRPC handler and wire it into the appropriate command.

## Database Changes

Create a new ordered up/down migration for every schema change; do not rewrite an applied migration. Keep SQL constraints aligned with domain invariants, especially workspace scoping, optimistic versions, idempotency, and lease fencing. Describe upgrade, rollback, and operational impact in the PR and relevant docs.

## Coding Style

Use idiomatic Go and accept `gofmt` output. Keep package names short and lowercase, exported names `PascalCase`, unexported names `camelCase`, and filenames lowercase. Use imperative command names (`StartRun`) and past-tense event names (`RunStarted`). Preserve bounded-context interfaces; do not introduce a catch-all `utils` package.

Pass `context.Context` through I/O boundaries. Wrap errors with useful operation context without exposing secrets. Keep nondeterministic model output behind validation before it can change workflow state.

## Testing

Keep unit tests beside their packages and deterministic. Prefer table-driven tests for state machines, validation, and policy matrices. Name tests `TestType_Method_Scenario` where practical. Every bug fix needs a regression test.

Use `//go:build integration` only for tests that require external infrastructure. Integration tests must skip clearly when required environment variables are absent; they must not silently replace a real dependency with an in-memory fake.

## Configuration and Secrets

`.env.example` lists configuration names and deliberately contains no real credentials. Never commit tokens, authorization codes, webhook secrets, provider credentials, or secret-manager values. Store only an opaque `credential_ref` in POS persistence. Never place secrets in Protobuf messages, prompts, logs, artifacts, capability metadata, or approval payloads.

`POS_DEV_GATEWAY_ENABLED=true` and `POS_INTEGRATIONS_MODE=mock` are local-only. Mock provider responses must remain explicitly labelled and must never claim that a real email, booking, checkout, calendar mutation, or trade happened. Cloud deployments must disable the dev Gateway endpoints.

## Documentation Expectations

Update documentation in the same change when behavior, configuration, topology, API exposure, migrations, or operational recovery changes. Keep the implementation-status matrix honest. Record a durable architecture reversal as a new ADR rather than silently editing an accepted decision.

## Commit and Pull Request Guidelines

Use concise imperative subjects with an optional scope, for example `workflow: persist step attempts`. Keep commits focused. Pull requests should explain the change and rationale, list verification commands, link RFC/ADR sections, and call out schema, API, security, and operational impacts.

## Agent-Specific Instructions

Treat this file and repository contents as the complete project context. Do not read or depend on global Codex, agent, skill, memory, or user-profile configuration. Preserve unrelated work in a dirty worktree. Keep agent-generated state out of version control; `.codex/` is intentionally ignored.

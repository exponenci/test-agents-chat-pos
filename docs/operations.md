# Operations

This is an operational contract for the target durable topology. The repository currently provides infrastructure adapters and `cmd/runtime`, but does not yet compose a complete production core/worker deployment; see the status matrix in the root `README.md`.

## Configuration and secrets

Configuration is environment-driven. `POS_DATABASE_URL`, `POS_NATS_URL`, S3 endpoint/bucket, public service addresses, and worker identity are ordinary configuration. Provider credentials and Telegram/LLM tokens are secrets and must be injected by the deployment secret manager. `provider_accounts.credential_ref` stores only the external secret reference.

| Variable | Used by | Required | Meaning |
|---|---|---|---|
| `POS_DATABASE_URL` | `cmd/runtime`, PostgreSQL adapters, `make migrate` | durable runtime | PostgreSQL connection URL |
| `POS_NATS_URL` | `cmd/runtime`, JetStream adapters | durable runtime | NATS server URL |
| `POS_ARTIFACT_ENDPOINT` | future S3 composition | durable artifacts | S3-compatible endpoint |
| `POS_ARTIFACT_BUCKET` | future S3 composition | durable artifacts | artifact bucket |
| `POS_ARTIFACT_ACCESS_KEY`, `POS_ARTIFACT_SECRET_KEY` | future S3 composition | static MinIO auth only | development S3 credentials; use workload/secret-manager auth in production |
| `POS_HTTP_ADDR` | all HTTP commands | no | listen address; command-specific default applies |
| `POS_CORE_URL` | `cmd/gateway` | no | Workflow API base URL, default `http://localhost:8080` |
| `POS_DEFAULT_WORKSPACE_ID`, `POS_DEFAULT_USER_ID`, `POS_DEFAULT_ACTOR_ID` | `cmd/gateway` | current prototype | static local identity mapping; replace in production |
| `TELEGRAM_BOT_TOKEN`, `TELEGRAM_WEBHOOK_SECRET` | `cmd/gateway` | Telegram use | Telegram credentials |
| `POS_TEST_DATABASE_URL`, `POS_TEST_NATS_URL` | integration tests | test-dependent | isolated infrastructure endpoints |

`POS_WORKER_ID` and `POS_MCP_TEST_ENDPOINT` are reserved in `.env.example` for the pending durable worker composition; current commands do not consume them.

## Startup order

1. Start PostgreSQL with pgvector, NATS JetStream, and the S3-compatible store.
2. Apply ordered migrations with `make migrate`.
3. Start core/runtime services and outbox publishers.
4. Start durable pull workers.
5. Start MCP capability servers and mark healthy capabilities `AVAILABLE`.
6. Start Gateway and register the Telegram webhook.

`make migrate` currently applies only the initial migration and is safe only for a fresh database. The local Compose stack applies it automatically when the PostgreSQL volume is first initialized.

Readiness must fail if authoritative PostgreSQL is unavailable. A missing optional provider should degrade only its capabilities.

Current endpoints:

- `cmd/core`: `/healthz`; it is an in-memory local slice, so this is liveness rather than durable readiness.
- `cmd/runtime`: `/healthz`; returns `503` when PostgreSQL or NATS is unhealthy.
- `cmd/gateway`: `/healthz`; reports whether a Telegram token is configured.
- `cmd/worker`: `/healthz`, `/readyz`, `/version`; readiness is currently a placeholder and has no dependency checks.
- `cmd/mcp`: `/healthz`; reports protocol and stateless mode.

## Recovery model

- State is committed before a broker acknowledgement.
- Outbox rows are locked with `FOR UPDATE SKIP LOCKED`, published, then marked published in the same claim transaction.
- Actor work is claimed using a PostgreSQL lease token and expiry. A worker that lost its token cannot commit.
- JetStream may redeliver any job; invocation and external-action idempotency keys collapse duplicates.
- On process restart, `Coordinator.Recover` returns interrupted local steps to a claimable state. PostgreSQL invocations with expired leases can be reclaimed directly.
- A timeout after a non-idempotent external action is `UNKNOWN_EXTERNAL_STATE`; reconciliation is required before retry.

## Production settings

- Change JetStream stream replication from 1 in local bootstrap to 3 in production.
- Use TLS for ConnectRPC, PostgreSQL, NATS, MCP, and S3 connections.
- Place remote MCP authorization in the HTTP transport/OAuth handler, not tool arguments.
- Monitor `num_pending`, `num_ack_pending`, `num_redelivered`, oldest pending age, processing latency, and DLQ counts separately.
- Back up PostgreSQL and versioned object storage together; artifacts are verified by stored SHA-256.
- Replace the prototype Gateway's static workspace/user mapping with persisted identity resolution before exposing it to multiple users.
- Add authentication and authorization to ConnectRPC endpoints; current local commands do not provide an internet-facing security boundary.
- Run schema migrations through a versioned deployment step; the repository does not yet include a production migration runner.

## Self-evolution

A capability gap blocks the original Run. `evolution.DevelopmentPlan` creates a separate development Run for discovery, adapter generation, sandbox build/test/security checks, candidate registration, exact deployment approval, rollout, and health check. Only a privileged deployment controller may deploy the resulting artifact. Successful health checks mark the capability available and allow the original Run to resume.

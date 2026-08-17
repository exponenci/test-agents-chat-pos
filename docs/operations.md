# Operations

This is the operational contract for the composed durable topology. The commands are runnable, but production still requires operator-supplied credentials, TLS/HA, a concrete deployment adapter, monitoring, and backups.

## Configuration and secrets

Configuration is environment-driven. `POS_DATABASE_URL`, `POS_NATS_URL`, S3 endpoint/bucket, public service addresses, and worker identity are ordinary configuration. Provider credentials and Telegram/LLM tokens are secrets and must be injected by the deployment secret manager. `provider_accounts.credential_ref` stores only the external secret reference.

| Variable | Used by | Required | Meaning |
|---|---|---|---|
| `POS_DATABASE_URL` | `cmd/runtime`, PostgreSQL adapters, `make migrate` | durable runtime | PostgreSQL connection URL |
| `POS_NATS_URL` | `cmd/runtime`, JetStream adapters | durable runtime | NATS server URL |
| `POS_ARTIFACT_ENDPOINT`, `POS_ARTIFACT_BUCKET` | `cmd/worker` | durable worker | S3-compatible artifact store |
| `POS_ARTIFACT_ACCESS_KEY`, `POS_ARTIFACT_SECRET_KEY` | `cmd/worker` | static MinIO auth only | development credentials; use workload/secret-manager auth in production |
| `POS_HTTP_ADDR` | all HTTP commands | no | listen address; command-specific default applies |
| `POS_CORE_URL` | `cmd/gateway` | no | Workflow API base URL, default `http://localhost:8080` |
| `POS_GATEWAY_URL` | `cmd/core` | no | Gateway callback base URL, default `http://localhost:8081` |
| `POS_CORE_MODE` | `cmd/core` | durable deployment | `durable` for PostgreSQL; defaults to `memory` |
| `POS_WORKER_HTTP_ADDR`, `POS_WORKER_ID` | `cmd/worker` | no | worker health address and lease owner identity |
| `POS_DEFAULT_WORKSPACE_ID`, `POS_DEFAULT_USER_ID` | `cmd/gateway` | current prototype | static local user/workspace mapping; replace in production |
| `POS_DEFAULT_WORKSPACE_NAME` | `cmd/bootstrap` | no | local workspace display name |
| `POS_DEFAULT_TIMEZONE` | bootstrap/core/worker | no | workspace and user-date interpretation; defaults to `Europe/Moscow` in Compose |
| `POS_ACTOR_IDS` | core/bootstrap | multi-persona use | comma-separated durable actor identities |
| `POS_INTERNAL_AUTH_TOKEN` | core/Gateway/runtime/worker | production | shared internal bearer token; rotate through the secret manager |
| `POS_ALLOWED_PROVIDER_USER_IDS` | Gateway | multi-user boundary | comma-separated numeric IDs or `provider:id` entries |
| `POS_REQUIRE_PROVIDER_ALLOWLIST` | Gateway | production | set `true` to fail closed when the allowlist is empty |
| `POS_LLM_BASE_URL`, `POS_LLM_MODEL`, `POS_LLM_API_KEY` | core/worker | model execution | OpenAI-compatible provider; all three are required together |
| `POS_LLM_PLAN_ENABLED` | core | no | enable schema-validated model-created workflow DAGs |
| `POS_MCP_BINDINGS_JSON` | core/worker | real capabilities | JSON capability bindings; credentials are named with `token_env` |
| `POS_PUBLIC_GATEWAY_URL` | `cmd/telegram-admin` | webhook registration | public HTTPS Gateway origin |
| `POS_TELEGRAM_VERIFY_ON_START` | Gateway | no | call Telegram `getMe` before accepting traffic |
| `POS_TELEGRAM_BOT_IDS` | `cmd/gateway` | multi-bot Telegram use | stable bot IDs; each becomes a webhook suffix |
| `POS_TELEGRAM_BOT_<ID>_ACTOR_ID`, `POS_TELEGRAM_BOT_<ID>_DISPLAY_NAME` | `cmd/gateway` | each listed bot | trusted actor route and non-secret descriptive metadata |
| `TELEGRAM_BOT_<ID>_TOKEN`, `TELEGRAM_BOT_<ID>_WEBHOOK_SECRET` | `cmd/gateway` | each listed bot | independent BotFather token and webhook verification secret |
| `POS_TEST_DATABASE_URL`, `POS_TEST_NATS_URL` | integration tests | test-dependent | isolated infrastructure endpoints |
| `POS_DEV_GATEWAY_ENABLED` | Gateway | local only | mount token-free `/dev/messages/{bot_id}` and `/dev/outbox` |
| `POS_INTEGRATIONS_MODE` | reference integrations | local only | currently only `mock`; live providers are remote MCP bindings |

Hyphens in a bot ID become underscores in its environment-variable suffix. Gateway exposes bot ID, actor ID, and display name—but no secrets—on `/healthz`. `POS_MCP_BINDINGS_JSON` contains endpoints and secret environment-variable names, never secret values, for example `[{"capability":"calendar.create","endpoint":"https://mcp.example","tool":"create_event","token_env":"CALENDAR_MCP_TOKEN","risk_level":2}]`.

## Startup order

1. Start PostgreSQL with pgvector, NATS JetStream, and the S3-compatible store.
2. Apply ordered migrations with `make migrate`.
3. Run `make bootstrap` to create/update the workspace and persona bindings.
4. Start the integration MCP server, durable core (`POS_CORE_MODE=durable`), Gateway, runtime, and one or more workers. `make compose-up` performs this composition after dependency health checks.
5. Verify `/healthz` on ports 8080–8083.
6. Start MCP capability servers and mark healthy capabilities `AVAILABLE`.
7. Set `POS_PUBLIC_GATEWAY_URL` and run `make telegram-webhooks`; it verifies each token and registers `/telegram/webhook/<bot-id>`.

`make migrate` applies the current ordered migrations and is safe only for a fresh database. Compose applies all three automatically only when the PostgreSQL volume is first initialized. Upgrade an existing database by applying only its missing migrations in order.

Readiness must fail if authoritative PostgreSQL is unavailable. A missing optional provider should degrade only its capabilities.

Current endpoints:

- `cmd/core`: `/healthz`; includes the selected memory/durable mode.
- `cmd/runtime`: `/healthz`; returns `503` when PostgreSQL or NATS is unhealthy.
- `cmd/gateway`: `/healthz`; reports configured bot count and non-secret actor-route metadata.
- `cmd/worker`: `/healthz`; returns `503` if PostgreSQL is unavailable or no actor is registered, and reports whether a model is enabled without revealing provider details.
- `cmd/mcp`: `/healthz`; reports protocol and stateless mode.

## Recovery model

- State is committed before a broker acknowledgement.
- Run conversation metadata preserves the originating bot/chat/topic. Gateway persists inbound results and outbound delivery attempts by provider-account-scoped idempotency key.
- Outbox rows are locked with `FOR UPDATE SKIP LOCKED`, published, then marked published in the same claim transaction.
- Actor work is claimed using a PostgreSQL lease token, heartbeat, and expiry. A worker that lost its token cannot commit. Completed invocation results remain undispatched until Coordinator accepts them; core drains these rows before durable recovery.
- JetStream may redeliver any job; invocation and external-action idempotency keys collapse duplicates.
- In memory mode, `Coordinator.Recover` resets interrupted local work. Durable mode uses `RecoverDurable`: active invocation leases survive core restarts and only expired leases are reclaimed.
- Schedules and Gateway retries use equivalent lease expiry. Scheduled `StartRun` calls derive idempotency from schedule ID and fire time.
- A timeout after a non-idempotent external action is `UNKNOWN_EXTERNAL_STATE`; reconciliation is required before retry.

## Production settings

- Change JetStream stream replication from 1 in local bootstrap to 3 in production.
- Use TLS for ConnectRPC, PostgreSQL, NATS, MCP, and S3 connections.
- Place remote MCP authorization in the HTTP transport/OAuth handler, not tool arguments.
- Set `POS_DEV_GATEWAY_ENABLED=false`; `/dev/*` is strictly a local test transport.
- Monitor `num_pending`, `num_ack_pending`, `num_redelivered`, oldest pending age, processing latency, and DLQ counts separately.
- Back up PostgreSQL and versioned object storage together; artifacts are verified by stored SHA-256.
- Set a strong `POS_INTERNAL_AUTH_TOKEN`, require the provider allowlist, and place services on a private network. The included bearer layer is service authentication, not a replacement for workload identity/mTLS in a larger deployment.
- Provision a distinct workspace deployment (or a membership resolver) for unrelated tenants. All repositories remain workspace-scoped, while the current Gateway maps one configured deployment to its default workspace.
- Run schema migrations through a versioned deployment step; the repository does not yet include a production migration runner.

## Self-evolution

A capability gap blocks the original Run. `evolution.DevelopmentPlan` creates a separate development Run for discovery, adapter generation, sandbox build/test/security checks, candidate registration, exact deployment approval, rollout, and health check. `capability_releases` stores restartable phase state. Production should use `ContainerSandbox`: it accepts only a symlink-resolved child of its staging root and executes fixed vendored Go commands with no network, read-only mounts/root, dropped capabilities, no-new-privileges, and CPU/memory/PID limits. `GoSandbox` is a local-development verifier and is not a security boundary. Operators must provide approval and deployment adapters; successful health checks activate the release, while failures invoke rollback before the original Run may resume.

## Proactive behavior

The `schedule.create` capability writes an idempotent recurring schedule. Runtime claims due schedules and calls core with the original provider/chat/thread route. A request such as “каждое утро присылай…” uses this path; more exact first-fire times should be supplied as RFC3339 and intervals as Go durations. Telegram bots cannot observe when a user merely opens Telegram—the Bot API exposes messages, not presence—so “30 minutes after login” must be modeled as 30 minutes after the first observed message or replaced by a fixed schedule.

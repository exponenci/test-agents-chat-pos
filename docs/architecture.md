# Architecture

This document maps the RFC ambition to the code that exists today. [`deep-research-report.md`](../deep-research-report.md) remains the normative product RFC; the status table in the root [`README.md`](../README.md) records what is and is not wired.

## Runtime model

```text
Telegram / future clients
          |
       Gateway
          |
   ConnectRPC commands
          v
  Planner -> Coordinator -> persisted Run / DAG / attempts
                 |                    |
                 |                    +-> event + transactional outbox
                 v                                      |
          actor invocation                              v
                 |                                NATS JetStream
                 v
              Worker -> Actor -> MCP capability -> provider / artifact
                 |
          lease-fenced result
                 v
             Coordinator
```

The Coordinator is a deterministic state machine. A planner may propose a plan or patch, but validation and the Coordinator decide whether it can affect persisted state. Actors execute one bounded invocation; they do not own Run progression.

User-visible identity is intentionally plural. One shared Gateway hosts multiple Telegram provider accounts, and each account maps to a distinct actor. Thus finance, routine, wellbeing, and development personas appear as separate Telegram bots without duplicating the workflow control plane.

The diagram is implemented by four processes: durable `cmd/core` owns transitions, `cmd/worker` claims and executes persona invocations, `cmd/runtime` publishes outbox events and dispatches schedules, and `cmd/gateway` owns provider delivery. Memory mode remains available for tests and the token-free demo.

## State ownership

| State | Authoritative durable owner | Local/test implementation |
|---|---|---|
| Runs, steps, dependencies, attempts | PostgreSQL via `workflow.PostgresRepository` | `workflow.MemoryRepository` |
| Actor invocation leases/results | PostgreSQL via `runtime.PostgresInvocationStore` | in-process runtime queue |
| Events and publish intent | PostgreSQL events + outbox | `eventstore.Store` |
| Async delivery | NATS JetStream | `platform.LocalBus` where useful |
| Artifacts | S3-compatible object store + PostgreSQL metadata | `artifact.MemoryStore` |
| Memory | PostgreSQL/pgvector | `memory.Store` |
| Schedules | PostgreSQL schedules with claim leases and command idempotency | `scheduler.Scheduler` |
| Approval tokens | PostgreSQL, digest-only | `policy.ApprovalStore` |
| Provider action idempotency | PostgreSQL `external_actions` | none |
| Conversation routes | PostgreSQL `conversation_bindings` and Run metadata | in-memory resolver and Run metadata |
| Persona definitions | versioned `agent_specs` + `agent_instances` | `persona.MemoryStore` and default team |
| Delegation attribution | PostgreSQL `delegations`, steps, and artifacts | attributed workflow steps/artifacts |
| Gateway inbox/outbox | PostgreSQL `gateway_inbox` and `gateway_deliveries` | process-local `gateway.StateStore` |
| Conversation history/audit | PostgreSQL `conversation_messages` and `audit_log` | none |
| Capability rollout | PostgreSQL `capability_releases` | test release stores/fakes |

PostgreSQL is the source of truth. JetStream transports notifications and jobs and may redeliver them; consumers must recover from PostgreSQL and deduplicate by stable keys.

## Package map

| Package | Responsibility |
|---|---|
| `internal/workflow` | Run/Step model, plan validation, deterministic transitions, repository interfaces, PostgreSQL persistence |
| `internal/planner` | deterministic starter plan and schema-validated LLM plan adapter |
| `internal/runtime` | actor contract, model personas, bounded prompt construction, invocation leases/heartbeats, durable result dispatch |
| `internal/model` | OpenAI-compatible model transport with secret-safe configuration |
| `internal/capability` | versioned capability registry and availability state |
| `internal/mcp` | local capability client and stateless remote MCP client |
| `internal/builtin` | local context, timeline, journal/task, routine, and message capabilities |
| `internal/integrations` | token-free provider contract reference with explicit mock/idempotency behavior |
| `internal/policy` | deterministic rules and exact-action approvals |
| `internal/eventstore`, `internal/outbox`, `internal/platform` | immutable event envelopes, transactional publish intent, publisher abstractions/local bus |
| `internal/nats` | JetStream streams, durable pull consumption, explicit acknowledgement, metrics |
| `internal/artifact` | workspace-scoped content storage and SHA-256 verification |
| `internal/memory` | typed memory, provenance, lexical/semantic retrieval, forgetting |
| `internal/item` | typed workspace timeline items with optimistic versions |
| `internal/routine` | routine definition validation and missing-reason follow-up logic |
| `internal/scheduler` | in-memory timers and durable recurring command claims/dispatch |
| `internal/gateway` | durable provider-account ingestion/delivery, trusted actor routes, Telegram operations/rate limits, and multi-bot configuration |
| `internal/provider` | provider action idempotency and opaque secret resolution |
| `internal/persona` | versioned names, roles, instructions, tone, capabilities, model/memory/risk policy, and actor bindings |
| `internal/evolution` | approval-gated development workflow plus resumable sandbox/release/rollback control |
| `internal/security` | internal bearer authentication and durable audit records |
| `internal/api` | ConnectRPC adapters for the implemented Workflow services |
| `internal/postgres` | database pool construction and required configuration validation |
| `internal/server` | common lifecycle endpoints for placeholder service processes |
| `internal/id` | sortable unique identifiers used by domain records |

## Correctness boundaries

### Workflow and planning

Plans are DAGs. Validation rejects duplicate IDs, missing dependencies, cycles, and unsafe patches to completed history. Coordinator updates use optimistic versions. Starting a Run with the same workspace-scoped idempotency key returns the existing Run.

### Delivery and leases

JetStream is at least once. A job is acknowledged only after durable state is committed. PostgreSQL invocation claims carry a random lease token and expiry; workers heartbeat the lease and completion checks the exact token. Results have a separate durable dispatch marker, closing the crash window between actor completion and workflow progression. Gateway messages use the same pattern through durable inbox and retryable delivery rows.

### Policy and approvals

Policy is evaluated before capability execution. Rules are typed and deterministic; deny overrides allow and absence of an allow fails closed. Approval tokens are stored as digests and bind workspace, Run, Step, actor, tool, normalized arguments, risk, expiry, and one-time use.

### Tenant and secret isolation

Workspace identity is part of repository access and idempotency scope. Actors see bounded invocation context and registered MCP capabilities, never database/NATS handles or provider secrets. Provider accounts persist only an opaque `credential_ref`; resolution happens at execution time.

An external transport identity includes both provider and provider account. The account identifies which user-visible bot is speaking. It is part of inbound deduplication and outbound route selection; actor identity is selected from trusted route configuration rather than webhook content.

Run metadata carries the originating chat, bot, thread, and private/group mode. Coordinator notifications send success, retry, failure, blocked, canceled, and approval-needed states back through Gateway. In a private chat, intermediate specialist output is hidden and the contacted bot returns the synthesis. In a group or forum topic, each specialist step is routed to that specialist's bot account and the Chief bot returns the final synthesis.

Explicit team/opinion requests produce parallel specialist `delegate.opinion` steps followed by a dependency-linked `delegate.synthesize` step. Each opinion is an attributed artifact. With model settings, every persona builds a bounded prompt from its versioned specification, scoped memory, run context, and dependency artifacts. Without tokens, the deterministic actor preserves the same orchestration path.

### Self-evolution

A missing capability blocks the original Run. `evolution.DevelopmentPlan` describes discovery, generation, sandbox verification, candidate registration, exact deployment approval, rollout, and health checking as a separate Run. `ReleaseController` persists phase boundaries, waits for an approval gate, checks deployment health, and rolls back failures. `ContainerSandbox` runs fixed vendored Go checks with no network, read-only mounts, dropped privileges, and resource limits; the lighter `GoSandbox` is development-only. The deployment-specific implementation remains an operator-supplied adapter because restart mechanisms differ by environment.

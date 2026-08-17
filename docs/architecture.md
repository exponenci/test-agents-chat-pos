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

The diagram is the target durable topology. Today, `cmd/core` executes the same logical flow entirely in memory. `cmd/runtime` runs PostgreSQL outbox and scheduler loops. A production command that composes the PostgreSQL repository, invocation consumer, actor execution, and result callback is still pending.

## State ownership

| State | Authoritative durable owner | Local/test implementation |
|---|---|---|
| Runs, steps, dependencies, attempts | PostgreSQL via `workflow.PostgresRepository` | `workflow.MemoryRepository` |
| Actor invocation leases/results | PostgreSQL via `runtime.PostgresInvocationStore` | in-process runtime queue |
| Events and publish intent | PostgreSQL events + outbox | `eventstore.Store` |
| Async delivery | NATS JetStream | `platform.LocalBus` where useful |
| Artifacts | S3-compatible object store + PostgreSQL metadata | `artifact.MemoryStore` |
| Memory | PostgreSQL/pgvector | `memory.Store` |
| Schedules | PostgreSQL schedules/outbox | `scheduler.Scheduler` |
| Approval tokens | PostgreSQL, digest-only | `policy.ApprovalStore` |
| Provider action idempotency | PostgreSQL `external_actions` | none |

PostgreSQL is the source of truth. JetStream transports notifications and jobs and may redeliver them; consumers must recover from PostgreSQL and deduplicate by stable keys.

## Package map

| Package | Responsibility |
|---|---|
| `internal/workflow` | Run/Step model, plan validation, deterministic transitions, repository interfaces, PostgreSQL persistence |
| `internal/planner` | deterministic starter plan and schema-validated LLM plan adapter |
| `internal/runtime` | actor contract, bounded local queue, prompt construction, PostgreSQL invocation leasing |
| `internal/capability` | versioned capability registry and availability state |
| `internal/mcp` | local capability client and stateless remote MCP client |
| `internal/policy` | deterministic rules and exact-action approvals |
| `internal/eventstore`, `internal/outbox`, `internal/platform` | immutable event envelopes, transactional publish intent, publisher abstractions/local bus |
| `internal/nats` | JetStream streams, durable pull consumption, explicit acknowledgement, metrics |
| `internal/artifact` | workspace-scoped content storage and SHA-256 verification |
| `internal/memory` | typed memory, provenance, lexical/semantic retrieval, forgetting |
| `internal/item` | typed workspace timeline items with optimistic versions |
| `internal/routine` | routine definition validation and missing-reason follow-up logic |
| `internal/scheduler` | in-memory timers and durable due-command enqueueing |
| `internal/gateway` | transport-neutral ingestion/delivery and Telegram adapter |
| `internal/provider` | provider action idempotency and opaque secret resolution |
| `internal/evolution` | approval-gated capability development workflow construction |
| `internal/api` | ConnectRPC adapters for the implemented Workflow services |
| `internal/postgres` | database pool construction and required configuration validation |
| `internal/server` | common lifecycle endpoints for placeholder service processes |
| `internal/id` | sortable unique identifiers used by domain records |

## Correctness boundaries

### Workflow and planning

Plans are DAGs. Validation rejects duplicate IDs, missing dependencies, cycles, and unsafe patches to completed history. Coordinator updates use optimistic versions. Starting a Run with the same workspace-scoped idempotency key returns the existing Run.

### Delivery and leases

JetStream is at least once. A job is acknowledged only after durable state is committed. PostgreSQL invocation claims carry a random lease token and expiry; completion checks that exact token, preventing a stale worker from committing after another worker reclaims the job.

### Policy and approvals

Policy is evaluated before capability execution. Rules are typed and deterministic; deny overrides allow and absence of an allow fails closed. Approval tokens are stored as digests and bind workspace, Run, Step, actor, tool, normalized arguments, risk, expiry, and one-time use.

### Tenant and secret isolation

Workspace identity is part of repository access and idempotency scope. Actors see bounded invocation context and registered MCP capabilities, never database/NATS handles or provider secrets. Provider accounts persist only an opaque `credential_ref`; resolution happens at execution time.

### Self-evolution

A missing capability blocks the original Run. `evolution.DevelopmentPlan` describes discovery, generation, sandbox verification, candidate registration, exact deployment approval, rollout, and health checking as a separate Run. The code models this control flow, but an operational sandbox/deployment controller is not yet wired.

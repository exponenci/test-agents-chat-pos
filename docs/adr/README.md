# Accepted architecture decisions

These decisions implement the normative RFC. Revisit them through a new ADR rather than silently changing behavior.

| ADR | Status | Decision |
|---|---|---|
| 001 Go | Accepted | Go is the runtime language. |
| 002 ConnectRPC | Accepted | Protobuf + ConnectRPC is the synchronous internal API. |
| 003 Event model | Accepted | Mutable domain projections plus immutable event history; not full event sourcing. |
| 004 JetStream | Accepted | Durable asynchronous events/jobs use JetStream with at-least-once delivery. |
| 005 Outbox | Accepted | Database state and outbox record are committed atomically. |
| 006 Workflow | Accepted | A deterministic persisted Coordinator owns Run/Step progression. |
| 007 Actors | Accepted | Actor identity is durable; worker activation and LLM context are ephemeral. |
| 008 MCP | Accepted | MCP is the only agent capability/tool/resource boundary. HTTP is stateless for MCP 2026-07-28. |
| 009 PostgreSQL | Accepted | PostgreSQL is authoritative for domain, workflow, policy, approvals, and idempotency. |
| 010 pgvector | Accepted | Semantic vectors share PostgreSQL; exact search precedes HNSW adoption. |
| 011 Artifacts | Accepted | Large outputs use S3-compatible object storage with content digest metadata in PostgreSQL. |
| 012 Risk policy | Accepted | Typed deterministic policy decides allow/deny/approval; deny wins. R4 requires explicit approval. |
| 013 Evolution | Accepted | Generated code passes sandbox build/test/security and deployment approval; actors cannot mutate the control plane. |
| 014 Versioning | Accepted | Proto packages use `vN`; field numbers are never reused; persisted events use explicit schema versions/upcasters. |


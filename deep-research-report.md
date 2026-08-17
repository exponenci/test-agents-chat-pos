# RFC — POS Platform Runtime and Agent Architecture

## Executive summary

**Статус:** Proposed  
**Назначение:** нормативная архитектурная спецификация для реализации POS Runtime, workflow engine, actor runtime, памяти, MCP-интеграций и внутренних RPC.  
**Язык реализации ядра:** Go.  
**Дата базовой спецификации:** 15 августа 2026 года.

POS строится вокруг пяти различных типов состояния:

| Состояние | Что оно означает | Где хранится |
|---|---|---|
| Domain state | Что сейчас является фактом: задачи, routine, workspace, настройки | PostgreSQL |
| Event log | Что произошло | PostgreSQL, append-only |
| Workflow state | Что система сейчас делает и чего ждет | PostgreSQL |
| Memory | Что система знает и считает полезным в будущем | PostgreSQL + pgvector |
| Artifacts | Что система создала: файлы, отчеты, код, результаты | S3/MinIO + metadata в PostgreSQL |

**Главное архитектурное решение:** POS не должен иметь один центральный LLM-orchestrator, через который проходит вся система. Центральным компонентом исполнения является **детерминированный Coordinator**, который управляет `Run` и `Step`. LLM Planner используется только там, где требуется построить или изменить план. Специализированная работа выполняется `Actor`-ами.

```mermaid
flowchart TD
    U[User / Telegram / Web] --> G[Gateway]

    G --> WS[Workspace / Domain Services]
    G --> WF[Workflow Service]

    WF --> PL[Planner]
    WF --> CO[Coordinator]

    CO --> AR[Agent Runtime]

    AR --> A1[Actor]
    AR --> A2[Actor]
    AR --> A3[Actor]

    A1 --> MCP[MCP Client Layer]
    A2 --> MCP
    A3 --> MCP

    MCP --> C1[Calendar MCP]
    MCP --> C2[Search MCP]
    MCP --> C3[GitHub / Code MCP]
    MCP --> C4[External Providers]

    WS --> PG[(PostgreSQL)]
    WF --> PG
    AR --> PG

    PG --> OUT[Transactional Outbox]
    OUT --> NATS[NATS JetStream]

    NATS --> CO
    NATS --> AR
    NATS --> MB[Memory Builder]

    MB --> V[(pgvector)]
    AR --> OBJ[(S3 / MinIO)]
```

Для синхронного внутрисистемного API используется **Protobuf + ConnectRPC**. Connect генерирует типобезопасные клиенты и серверы из Protobuf и совместим с gRPC/gRPC-Web; Buf используется для генерации, lint и проверки breaking changes. citeturn0search4turn0search8turn0search20turn0search1turn0search21

Для асинхронной доставки событий и invocation jobs используется **NATS JetStream**. JetStream хранит сообщения, позволяет replay и дает at-least-once delivery, поэтому обработчики POS обязаны быть идемпотентными. Durable pull consumers подходят для worker pools, а `ack_pending`, `pending` и redelivery должны мониториться отдельно. citeturn0search6turn0search2turn2search13

Для доступа агентов к внешним возможностям используется **MCP**, а не собственный Tool SDK. В актуальной спецификации MCP от 28 июля 2026 года protocol-level sessions удалены, Streamable HTTP стал stateless, а состояние между вызовами должно передаваться явно. Поэтому Actor state, workflow state и memory принадлежат POS Runtime, а не MCP-сессии. MCP остается границей между агентом и capability. citeturn6search4turn6search5turn6search1

Для Go следует использовать официальный `modelcontextprotocol/go-sdk`, который на текущий момент относится к Tier 1 SDK. citeturn4search0turn4search1

**Важное изменение относительно ранних RFC:** v1 не должен реализовывать полный Event Sourcing для всех aggregate. Event log остается immutable и позволяет аудит, интеграцию и rebuild отдельных projections, но актуальное domain/workflow state хранится в обычных PostgreSQL tables. Полный Event Sourcing увеличивает сложность read models, migration и eventual consistency; официальная документация CQRS/Event Sourcing отдельно предупреждает об этой цене. citeturn1search2turn3search37

Это дает следующий базовый цикл:

```text
User intent
    ↓
Gateway
    ↓
Command / RPC
    ↓
Domain transaction
    ├── state mutation
    └── outbox event
            ↓
        JetStream
            ↓
        Coordinator
            ↓
       Actor Runtime
            ↓
          MCP
            ↓
      external action
            ↓
      result / artifact
            ↓
        Run advances
```

## Scope and architectural baseline

**Цели.** Runtime должен позволять реализовать три класса workspace без изменения фундаментальной модели: персональный помощник с долгоживущими routine и поручениями; автономное выполнение рабочих проектов; развитие capability workspace через контролируемое создание и deployment нового кода.

Runtime должен обеспечивать durable execution: падение worker, перезапуск сервиса или временная недоступность provider не должны уничтожать состояние `Run`. При этом POS не пытается обеспечить физическое exactly-once выполнение внешних действий: при distributed execution действие может быть начато более одного раза, поэтому именно idempotency, reconciliation и compensation являются базовыми механизмами надежности. Такая модель соответствует как at-least-once доставке JetStream, так и практикам durable workflow systems, где activity может фактически выполняться неоднократно даже при единственном логическом результате. citeturn2search25turn1search3turn1search6

**Не-цели v1.**

POS v1 не является Kubernetes-подобной платформой для произвольного untrusted code; не реализует собственный LLM protocol вместо MCP; не реализует академически полный actor framework; не требует отдельной базы на каждый bounded context; не гарантирует автоматическую компенсацию любого внешнего действия; не хранит все пользовательское знание как embeddings; не разрешает агентам самостоятельно менять control plane без policy gate.

**Bounded contexts.**

| Context | Ответственность | Не отвечает за |
|---|---|---|
| Workspace | Пользователи, membership, настройки, timezone, workspace policy | Workflow execution |
| Timeline | User-visible Item и chronological projection | Agent reasoning |
| Event Store | Immutable facts, correlation/causation | Business projections |
| Workflow | Goal, Run, DAG, Step, Attempt, checkpoint | Выполнение LLM/tool |
| Agent Runtime | AgentSpec, Actor identity, invocation execution | Global workflow planning |
| Planner | Создание Plan/PlanPatch | Durable execution |
| Memory | Core Profile, semantic/episodic/procedural knowledge | Authoritative domain state |
| Capability | Что Actor способен вызвать | Решение, когда это делать |
| Provider | Credentials/connectors/external account lifecycle | Agent reasoning |
| Scheduler | Durable timers и schedules | Business policy |
| Policy | Разрешение, approval и risk evaluation | Фактическое выполнение |
| Gateway | Transport normalization и delivery | Business state |

Ключевая граница:

```text
Planner answers:     "что имеет смысл сделать?"
Coordinator answers: "какой шаг сейчас разрешен к исполнению?"
Router answers:      "какой Actor/Capability это умеет?"
Policy answers:      "имеет ли он право это сделать?"
Actor answers:       "как выполнить конкретный шаг?"
```

Это лучше одного central LLM orchestrator, потому что durable state, authorization и retry semantics не зависят от недетерминированного model output.

| Вариант | Сильная сторона | Основная проблема | Решение POS |
|---|---|---|---|
| Один LLM orchestrator | Быстрый prototype | Огромный контекст, нет детерминированного control flow | Не использовать как control plane |
| Choreography только через события | Слабая связанность | Сложно определить владельца долгой цели | Использовать для reactions, не для Run |
| Durable Coordinator | Явное состояние и recovery | Нужно писать state machine | **Основная модель** |
| Готовый Temporal | Проверенная durable execution model | Дополнительная крупная platform dependency | Возможная будущая замена собственного Workflow Engine |

Оркестрация через coordinator хорошо соответствует saga-style процессам: последовательность локальных операций имеет явные compensating actions и может содержать необратимую pivot-операцию. citeturn3search5turn3search17

**Actor model.** POS использует идею virtual actor: actor имеет устойчивую логическую identity, но физический worker создается только на время invocation. Это тот же полезный принцип, который Orleans описывает как отделение логического существования actor от его текущей физической activation. POS при этом не зависит от Orleans и реализует более узкую модель поверх Go, PostgreSQL и JetStream. citeturn7search0turn7search10

```text
Actor identity: persistent
Actor configuration: persistent
Actor invocation record: persistent
Worker process: ephemeral
LLM context: ephemeral
MCP connection/request: ephemeral
```

По умолчанию одновременно исполняется не более одного stateful invocation для одной `AgentInstance`. Stateless AgentSpec может явно разрешать большую concurrency.

**События и commands не взаимозаменяемы.**

```text
Command:
    "CreateItem"
    "StartRun"
    "ApproveStep"

Event:
    "ItemCreated"
    "RunStarted"
    "StepApproved"
```

Command может завершиться ошибкой и ничего не изменить. Event означает уже совершившийся факт и не редактируется.

Синхронный путь:

```text
Service A → ConnectRPC → Service B
```

Асинхронный путь:

```text
transaction → outbox → JetStream → consumer
```

Изменение PostgreSQL и публикация в NATS нельзя выполнять двумя независимыми write operations: при падении между ними можно получить сохраненный state без event или event без state. Transactional Outbox сохраняет domain change и outbox record в одной DB transaction, после чего publisher доставляет event отдельно. citeturn3search0turn3search33

```mermaid
sequenceDiagram
    participant C as Command Handler
    participant DB as PostgreSQL
    participant O as Outbox Publisher
    participant N as JetStream
    participant X as Consumer

    C->>DB: BEGIN
    C->>DB: update domain state
    C->>DB: insert event
    C->>DB: insert outbox
    C->>DB: COMMIT

    O->>DB: claim unpublished rows
    O->>N: publish EventEnvelope
    N-->>O: ack
    O->>DB: mark published

    N->>X: deliver
    X->>X: idempotency check
    X-->>N: ack
```

Для нескольких outbox workers PostgreSQL `FOR UPDATE SKIP LOCKED` пригоден именно для queue-like tables, что прямо отмечено документацией PostgreSQL. citeturn3search2

## Domain and data contracts

В Proto ID задается как opaque `string`; конкретный формат ID остается implementation decision. Все timestamps записываются в UTC; timezone workspace используется только при интерпретации пользовательских дат и schedules.

**Основные entities и invariants.**

| Entity | Смысл | Главный invariant |
|---|---|---|
| `User` | Глобальная пользовательская identity | Telegram/email/etc. являются linked identities |
| `Workspace` | Изолированная область пользователя/команды | Любой user-owned record принадлежит ровно одному workspace |
| `AgentSpec` | Версионированное описание роли/модели/capabilities | Активная версия immutable |
| `AgentInstance` / `Actor` | Установка AgentSpec в Workspace | `(workspace_id, actor_id)` уникальны |
| `Item` | User-visible record timeline | Version изменяется оптимистически |
| `Event` | Immutable факт | ID уникален; payload после commit не меняется |
| `Memory` | Извлеченное знание | Всегда имеет provenance |
| `Run` | Исполнение пользовательской цели | Содержит одну активную plan version |
| `Step` | Единица durable execution | Dependencies образуют DAG |
| `StepAttempt` | Конкретная попытка выполнения | Immutable history attempts |
| `Artifact` | Материальный output | Content-addressable digest сохраняется |
| `Capability` | Доступная runtime возможность | Registry не содержит secrets |
| `Policy` | Authoritative разрешение | Deny имеет приоритет над allow |

**Event envelope.**

```proto
syntax = "proto3";

package pos.event.v1;

import "google/protobuf/any.proto";
import "google/protobuf/timestamp.proto";

message AggregateRef {
  string type = 1; // "item", "run", "actor", ...
  string id = 2;
}

message ActorRef {
  string type = 1; // user, actor, system
  string id = 2;
}

message EventEnvelope {
  string id = 1;
  string workspace_id = 2;

  uint64 global_sequence = 3;

  AggregateRef aggregate = 4;
  uint64 aggregate_version = 5;

  string event_type = 6;       // pos.workflow.step_succeeded
  uint32 schema_version = 7;   // payload schema version

  google.protobuf.Timestamp occurred_at = 8;
  google.protobuf.Timestamp recorded_at = 9;

  ActorRef produced_by = 10;

  string correlation_id = 11;
  string causation_id = 12;
  string idempotency_key = 13;

  google.protobuf.Any payload = 14;

  map<string, string> attributes = 15;
}
```

`occurred_at` принадлежит producer, `recorded_at` выставляет Event Store. `correlation_id` связывает весь пользовательский intent/run, `causation_id` связывает конкретную причинную цепочку.

Event payload должен быть отдельным typed Protobuf:

```proto
message StepSucceeded {
  string run_id = 1;
  string step_id = 2;
  string attempt_id = 3;
  repeated string artifact_ids = 4;
}
```

**Item.** `Item` не является универсальной таблицей для всей платформы. Это user-visible entity: journal entry, note, task, routine record, finance observation и похожие записи. Workflow, Capability, Policy и Actor хранятся отдельно.

```proto
package pos.item.v1;

import "google/protobuf/any.proto";
import "google/protobuf/timestamp.proto";

enum ItemStatus {
  ITEM_STATUS_UNSPECIFIED = 0;
  ITEM_STATUS_ACTIVE = 1;
  ITEM_STATUS_COMPLETED = 2;
  ITEM_STATUS_ARCHIVED = 3;
  ITEM_STATUS_DELETED = 4;
}

message Item {
  string id = 1;
  string workspace_id = 2;

  string kind = 3; // journal.entry, task, note, ...
  uint64 version = 4;

  string title = 5;
  ItemStatus status = 6;

  google.protobuf.Any body = 7;

  repeated string tag_ids = 8;

  google.protobuf.Timestamp effective_at = 9;
  google.protobuf.Timestamp created_at = 10;
  google.protobuf.Timestamp updated_at = 11;
}
```

`body` должен содержать зарегистрированный typed message. Например:

```proto
message JournalEntryBody {
  string text = 1;
}

message TaskBody {
  string description = 1;
  google.protobuf.Timestamp due_at = 2;
  string project_id = 3;
}
```

Сервер обязан проверять соответствие `kind ↔ type_url`, а не принимать произвольный `Any`.

**Memory.**

```proto
package pos.memory.v1;

import "google/protobuf/timestamp.proto";

enum MemoryKind {
  MEMORY_KIND_UNSPECIFIED = 0;
  MEMORY_KIND_CORE_PROFILE = 1;
  MEMORY_KIND_SEMANTIC = 2;
  MEMORY_KIND_EPISODIC = 3;
  MEMORY_KIND_PROCEDURAL = 4;
}

message Provenance {
  string source_type = 1; // event, item, artifact, user_assertion
  string source_id = 2;
}

message MemoryRecord {
  string id = 1;
  string workspace_id = 2;

  MemoryKind kind = 3;

  string subject = 4;
  string content = 5;

  float confidence = 6;

  google.protobuf.Timestamp valid_from = 7;
  google.protobuf.Timestamp valid_until = 8;
  google.protobuf.Timestamp last_confirmed_at = 9;

  repeated Provenance provenance = 10;

  string embedding_model = 11;
  uint32 embedding_version = 12;

  map<string, string> attributes = 13;

  google.protobuf.Timestamp created_at = 14;
  google.protobuf.Timestamp updated_at = 15;
}
```

`Working Set` не является долгоживущим типом memory: это runtime projection из последних events, текущего conversation context, активного Run и relevant artifacts. Это предотвращает загрязнение permanent memory transient information.

`ProceduralMemory` также не равна `Policy`: запись «пользователь предпочитает сначала показывать 3 варианта» может быть procedural memory; правило «транзакции > €50 требуют approval» является Policy и применяется независимо от LLM.

**Workflow.**

```proto
package pos.workflow.v1;

import "google/protobuf/any.proto";
import "google/protobuf/duration.proto";
import "google/protobuf/timestamp.proto";

enum RunStatus {
  RUN_STATUS_UNSPECIFIED = 0;
  RUN_STATUS_PLANNING = 1;
  RUN_STATUS_RUNNING = 2;
  RUN_STATUS_WAITING = 3;
  RUN_STATUS_BLOCKED = 4;
  RUN_STATUS_SUCCEEDED = 5;
  RUN_STATUS_FAILED = 6;
  RUN_STATUS_CANCELING = 7;
  RUN_STATUS_CANCELED = 8;
}

enum StepStatus {
  STEP_STATUS_UNSPECIFIED = 0;
  STEP_STATUS_PENDING = 1;
  STEP_STATUS_READY = 2;
  STEP_STATUS_RUNNING = 3;
  STEP_STATUS_WAITING_APPROVAL = 4;
  STEP_STATUS_BLOCKED = 5;
  STEP_STATUS_SUCCEEDED = 6;
  STEP_STATUS_FAILED = 7;
  STEP_STATUS_COMPENSATING = 8;
  STEP_STATUS_COMPENSATED = 9;
  STEP_STATUS_CANCELED = 10;
}

message RetryPolicy {
  uint32 max_attempts = 1;
  google.protobuf.Duration initial_backoff = 2;
  google.protobuf.Duration max_backoff = 3;
  double multiplier = 4;
}

message Step {
  string id = 1;
  string run_id = 2;

  string name = 3;
  string type = 4;

  repeated string dependency_ids = 5;

  string actor_id = 6;
  string required_capability = 7;

  StepStatus status = 8;

  google.protobuf.Any input = 9;
  repeated string input_artifact_ids = 10;
  repeated string output_artifact_ids = 11;

  RetryPolicy retry = 12;
  google.protobuf.Duration timeout = 13;

  string compensation_step_template_id = 14;

  uint32 risk_level = 15;
}

message Run {
  string id = 1;
  string workspace_id = 2;

  string goal = 3;
  RunStatus status = 4;

  uint64 plan_version = 5;

  repeated Step steps = 6;

  string created_by = 7;
  string policy_set_id = 8;

  google.protobuf.Timestamp created_at = 9;
  google.protobuf.Timestamp updated_at = 10;
}
```

Реальная database model должна хранить `runs`, `steps`, `step_dependencies` и `step_attempts` раздельно; `repeated Step` в Proto — read representation, а не указание хранить DAG одним JSON blob.

`StepAttempt` необходим отдельно:

```proto
message StepAttempt {
  string id = 1;
  string run_id = 2;
  string step_id = 3;
  uint32 attempt_number = 4;

  string invocation_id = 5;

  string worker_id = 6;
  string status = 7;

  string idempotency_key = 8;

  google.protobuf.Timestamp started_at = 9;
  google.protobuf.Timestamp finished_at = 10;

  string error_code = 11;
  string error_message = 12;
}
```

**Artifact.**

```proto
package pos.artifact.v1;

message Artifact {
  string id = 1;
  string workspace_id = 2;

  string run_id = 3;
  string step_id = 4;

  string kind = 5;
  string media_type = 6;

  string storage_uri = 7;
  string sha256 = 8;
  uint64 size_bytes = 9;

  string created_by_actor_id = 10;

  map<string, string> metadata = 11;
}
```

Large content не должен передаваться между actors как огромный protobuf или prompt. Actor передает `artifact_id`, а следующий step загружает только нужный content/summary.

**Capability Registry.**

```proto
package pos.capability.v1;

enum CapabilityStatus {
  CAPABILITY_STATUS_UNSPECIFIED = 0;
  CAPABILITY_STATUS_AVAILABLE = 1;
  CAPABILITY_STATUS_DEGRADED = 2;
  CAPABILITY_STATUS_DISABLED = 3;
}

message MCPBinding {
  string server_id = 1;
  repeated string tool_names = 2;
  repeated string resource_uri_patterns = 3;
}

message Capability {
  string id = 1;       // calendar.write
  string version = 2;

  string name = 3;
  CapabilityStatus status = 4;

  MCPBinding mcp = 5;

  repeated string required_permissions = 6;
  uint32 minimum_risk_level = 7;

  string schema_digest = 8;
  string source = 9;   // builtin, installed, generated

  map<string, string> metadata = 10;
}
```

Registry хранит metadata и binding, но **не OAuth tokens/API keys**.

**Policy.**

```proto
enum PolicyEffect {
  POLICY_EFFECT_UNSPECIFIED = 0;
  POLICY_EFFECT_ALLOW = 1;
  POLICY_EFFECT_DENY = 2;
  POLICY_EFFECT_REQUIRE_APPROVAL = 3;
}

message PolicyRule {
  string id = 1;

  string actor_pattern = 2;
  string capability_pattern = 3;
  string action_pattern = 4;

  PolicyEffect effect = 5;
  uint32 max_risk_level = 6;

  map<string, string> constraints = 7;
}
```

Policy engine должен работать на typed facts, а не просить LLM решить, разрешено ли действие.

## RPC and MCP contracts

Все внутренние synchronous contracts описываются `.proto` и реализуются через ConnectRPC. Commands и Queries разделяются на уровне сервисных интерфейсов, даже если первые версии запускают их в одном binary. Connect генерирует маршрутизацию и type-safe clients, а Buf должен запускать lint и breaking-change checks в CI. citeturn0search4turn0search17turn0search1

События не подписываются через Connect streaming RPC: delivery между backend components выполняется JetStream. Connect streaming остается допустимым для client-facing stream или admin/debug API. Connect поддерживает streaming и gRPC compatibility, но это не причина дублировать event bus. citeturn0search20

**Service surface.**

| Service | Commands | Queries |
|---|---|---|
| Gateway | `IngestMessage`, `SendMessage` | `GetDelivery` |
| EventStore | `Append` | `ReadStream`, `ReadByCorrelation` |
| Item | `CreateItem`, `UpdateItem`, `ArchiveItem`, `DeleteItem` | `GetItem`, `ListItems`, `SearchItems`, `GetTimeline` |
| Workspace | `CreateWorkspace`, `UpdateWorkspace`, `AddMember`, `RemoveMember` | `GetWorkspace`, `ListWorkspaces` |
| AgentRuntime | `PutAgentSpec`, `CreateActor`, `StartInvocation`, `CancelInvocation` | `GetActor`, `GetInvocation`, `ListActors` |
| Workflow | `StartRun`, `CancelRun`, `ApproveStep`, `ResumeRun` | `GetRun`, `ListRuns` |
| Planner | `CreatePlan`, `Replan` | — |
| Memory | `Consolidate`, `Forget`, `Rebuild` | `GetCoreProfile`, `SearchMemory` |
| Scheduler | `CreateSchedule`, `PauseSchedule`, `ResumeSchedule`, `DeleteSchedule` | `GetSchedule`, `ListSchedules` |
| Provider | `Connect`, `Disconnect`, `Sync` | `GetProvider`, `ListProviders`, `GetStatus` |
| System | — | `Health`, `Readiness`, `Version` |

`SystemService` намеренно не имеет удаленных `Shutdown` или arbitrary `ReloadConfig`: это deployment/control-plane operations, а не application RPC.

**Event Store.**

```proto
service EventStoreCommandService {
  rpc Append(AppendRequest) returns (AppendResponse);
}

service EventStoreQueryService {
  rpc ReadStream(ReadStreamRequest) returns (ReadStreamResponse);
  rpc ReadByCorrelation(ReadByCorrelationRequest)
      returns (ReadByCorrelationResponse);
}

message EventDraft {
  string event_type = 1;
  uint32 schema_version = 2;
  google.protobuf.Any payload = 3;
  string causation_id = 4;
  string correlation_id = 5;
  string idempotency_key = 6;
}

message AppendRequest {
  string workspace_id = 1;
  AggregateRef aggregate = 2;

  uint64 expected_version = 3;
  repeated EventDraft events = 4;
}

message AppendResponse {
  uint64 new_version = 1;
  repeated EventEnvelope events = 2;
}
```

`expected_version` дает optimistic concurrency для aggregate stream.

**Item.**

```proto
service ItemCommandService {
  rpc CreateItem(CreateItemRequest) returns (CreateItemResponse);
  rpc UpdateItem(UpdateItemRequest) returns (UpdateItemResponse);
  rpc ArchiveItem(ArchiveItemRequest) returns (ArchiveItemResponse);
  rpc DeleteItem(DeleteItemRequest) returns (DeleteItemResponse);
}

service ItemQueryService {
  rpc GetItem(GetItemRequest) returns (GetItemResponse);
  rpc ListItems(ListItemsRequest) returns (ListItemsResponse);
  rpc SearchItems(SearchItemsRequest) returns (SearchItemsResponse);
  rpc GetTimeline(GetTimelineRequest) returns (GetTimelineResponse);
}

message UpdateItemRequest {
  string workspace_id = 1;
  string item_id = 2;
  uint64 expected_version = 3;
  Item replacement = 4;
  string idempotency_key = 5;
}
```

Update API не должен называться `Save()`: command должен выражать intent и ожидания по версии.

**Gateway.**

```proto
message TransportIdentity {
  string provider = 1; // telegram
  string external_user_id = 2;
  string external_chat_id = 3;
}

message InboundMessage {
  string external_message_id = 1;
  TransportIdentity identity = 2;

  string text = 3;
  repeated string attachment_refs = 4;

  string reply_to_external_message_id = 5;
}

service GatewayCommandService {
  rpc IngestMessage(IngestMessageRequest)
      returns (IngestMessageResponse);

  rpc SendMessage(SendMessageRequest)
      returns (SendMessageResponse);
}
```

Telegram-specific adapter переводит update в этот generic contract. Domain code не знает Telegram API.

**Agent Runtime.**

```proto
service AgentRuntimeCommandService {
  rpc PutAgentSpec(PutAgentSpecRequest) returns (PutAgentSpecResponse);
  rpc CreateActor(CreateActorRequest) returns (CreateActorResponse);

  rpc StartInvocation(StartInvocationRequest)
      returns (StartInvocationResponse);

  rpc CancelInvocation(CancelInvocationRequest)
      returns (CancelInvocationResponse);
}

service AgentRuntimeQueryService {
  rpc GetActor(GetActorRequest) returns (GetActorResponse);
  rpc GetInvocation(GetInvocationRequest) returns (GetInvocationResponse);
  rpc ListActors(ListActorsRequest) returns (ListActorsResponse);
}

message StartInvocationRequest {
  string workspace_id = 1;
  string actor_id = 2;

  string run_id = 3;
  string step_id = 4;

  google.protobuf.Any input = 5;

  repeated string artifact_ids = 6;

  string idempotency_key = 7;
  google.protobuf.Timestamp deadline = 8;
}

message StartInvocationResponse {
  string invocation_id = 1;
  string status = 2; // accepted / duplicate / rejected
}
```

`StartInvocation` не держит RPC открытым до окончания LLM execution. Он durable-сохраняет invocation и возвращает ID. Completion приходит как event:

```text
pos.actor.invocation_started
pos.actor.invocation_succeeded
pos.actor.invocation_failed
pos.actor.invocation_canceled
```

**Workflow / Coordinator.**

```proto
service WorkflowCommandService {
  rpc StartRun(StartRunRequest) returns (StartRunResponse);
  rpc CancelRun(CancelRunRequest) returns (CancelRunResponse);
  rpc ApproveStep(ApproveStepRequest) returns (ApproveStepResponse);
  rpc ResumeRun(ResumeRunRequest) returns (ResumeRunResponse);
}

service WorkflowQueryService {
  rpc GetRun(GetRunRequest) returns (GetRunResponse);
  rpc ListRuns(ListRunsRequest) returns (ListRunsResponse);
}

message StartRunRequest {
  string workspace_id = 1;
  string goal = 2;

  google.protobuf.Any initial_context = 3;

  string actor_id = 4;
  string idempotency_key = 5;
}

message ApproveStepRequest {
  string workspace_id = 1;
  string run_id = 2;
  string step_id = 3;

  string approval_token = 4;
}
```

Coordinator itself не получает публичный метод `Tick()`: progression происходит через events и scheduler. Internal deterministic transition logic вызывается consumer-ом.

**Planner.**

```proto
service PlannerService {
  rpc CreatePlan(CreatePlanRequest) returns (CreatePlanResponse);
  rpc Replan(ReplanRequest) returns (ReplanResponse);
}

message CreatePlanRequest {
  string workspace_id = 1;
  string goal = 2;

  repeated string available_actor_ids = 3;
  repeated string capability_ids = 4;
  repeated string relevant_artifact_ids = 5;

  string policy_summary = 6;
}

message Plan {
  uint64 version = 1;
  repeated PlannedStep steps = 2;
}

message ReplanRequest {
  Run current_run = 1;
  string blocked_step_id = 2;
  string failure_code = 3;
  repeated string available_capability_ids = 4;
}

message PlanPatch {
  uint64 based_on_version = 1;
  repeated PlannedStep add_steps = 2;
  repeated string cancel_pending_step_ids = 3;
}
```

Planner не имеет права удалить или переписать уже `SUCCEEDED` step history.

**Memory.**

```proto
service MemoryCommandService {
  rpc Consolidate(ConsolidateRequest) returns (ConsolidateResponse);
  rpc Forget(ForgetRequest) returns (ForgetResponse);
  rpc Rebuild(RebuildRequest) returns (RebuildResponse);
}

service MemoryQueryService {
  rpc GetCoreProfile(GetCoreProfileRequest)
      returns (GetCoreProfileResponse);

  rpc SearchMemory(SearchMemoryRequest)
      returns (SearchMemoryResponse);
}

message SearchMemoryRequest {
  string workspace_id = 1;
  string query = 2;

  repeated MemoryKind kinds = 3;
  uint32 limit = 4;

  google.protobuf.Timestamp relevant_at = 5;
}
```

**Scheduler.**

```proto
service SchedulerCommandService {
  rpc CreateSchedule(CreateScheduleRequest)
      returns (CreateScheduleResponse);
  rpc PauseSchedule(PauseScheduleRequest)
      returns (PauseScheduleResponse);
  rpc ResumeSchedule(ResumeScheduleRequest)
      returns (ResumeScheduleResponse);
  rpc DeleteSchedule(DeleteScheduleRequest)
      returns (DeleteScheduleResponse);
}

message Schedule {
  string id = 1;
  string workspace_id = 2;

  string trigger_type = 3; // cron, after_event, absolute
  string expression = 4;
  string timezone = 5;

  google.protobuf.Any command = 6;

  bool enabled = 7;
}
```

Scheduler не вызывает Agent напрямую. Он порождает durable command/event, из которого затем запускается Run или другая domain operation.

**Provider.**

```proto
service ProviderCommandService {
  rpc Connect(ConnectProviderRequest) returns (ConnectProviderResponse);
  rpc Disconnect(DisconnectProviderRequest)
      returns (DisconnectProviderResponse);
  rpc Sync(SyncProviderRequest) returns (SyncProviderResponse);
}

service ProviderQueryService {
  rpc GetStatus(GetProviderStatusRequest)
      returns (GetProviderStatusResponse);
  rpc ListProviders(ListProvidersRequest)
      returns (ListProvidersResponse);
}
```

Provider context отвечает за account connection и credential lifecycle. Capability Registry отвечает за то, что эти providers позволяют делать.

**MCP mapping.**

```text
POS Agent Runtime      = MCP host/client
Capability adapter     = MCP server
External integration   = MCP server
Agent                  = consumer of discovered MCP tools/resources
```

MCP в актуальной спецификации различает Hosts, Clients и Servers; tools предоставляют действия, resources — данные/context. citeturn6search5turn0search23turn0search11

Для POS принимается правило:

| MCP primitive | POS semantics |
|---|---|
| Tool | Вычисление или действие; может иметь side effect |
| Resource | Read-only context, document, schema, state view |
| Task | Долгий lifecycle одного MCP request |
| Prompt | Не является authoritative POS AgentSpec |
| Elicitation | Внешнее/user interaction, если поддерживается |
| Authorization | Доступ runtime к удаленному MCP server |

MCP `Task` не заменяет `Run`. MCP Tasks предназначены для deferred/long-running выполнения конкретного protocol request; POS Run координирует множество actors, steps, approvals и capabilities. citeturn0search7turn0search15

Пример tool:

```json
{
  "name": "calendar.create_event",
  "description": "Create a calendar event",
  "inputSchema": {
    "type": "object",
    "properties": {
      "title": {"type": "string"},
      "start": {"type": "string", "format": "date-time"},
      "end": {"type": "string", "format": "date-time"}
    },
    "required": ["title", "start", "end"]
  },
  "outputSchema": {
    "type": "object",
    "properties": {
      "event_id": {"type": "string"}
    },
    "required": ["event_id"]
  }
}
```

Runtime никогда не доверяет одному `description`: policy evaluation использует Capability Registry metadata и configured risk level.

Resource URI POS:

```text
pos://workspace/{workspace_id}/item/{item_id}
pos://workspace/{workspace_id}/artifact/{artifact_id}
pos://workspace/{workspace_id}/memory/core-profile
```

MCP resources идентифицируются URI, что позволяет такой mapping без собственного resource protocol. citeturn0search23

Remote MCP используется через Streamable HTTP; локальный sandboxed MCP server может запускаться через stdio. В спецификации 2026-07-28 HTTP server stateless, обрабатывает POST requests независимо, а stdio предполагает subprocess с protocol messages через stdin/stdout. citeturn6search1turn6search2

MCP tool server обязан валидировать inputs, контролировать access и rate limits; sensitive tool calls должны дополнительно проходить POS Policy Engine. Эти требования согласуются с security guidance MCP. citeturn2search20turn2search5

## Runtime, workflow and memory semantics

**Go runtime contracts.**

```go
package runtime

import (
	"context"
	"time"
)

type ActorID string
type InvocationID string

type Invocation struct {
	ID             InvocationID
	WorkspaceID    string
	ActorID        ActorID
	RunID          string
	StepID         string
	IdempotencyKey string
	Deadline       time.Time

	Input       any
	ArtifactIDs []string
}

type Result struct {
	ArtifactIDs   []string
	Output        any
	CapabilityGap *CapabilityGap
}

type Actor interface {
	Spec() SpecRef
	Invoke(ctx context.Context, in InvocationContext) (Result, error)
}

type InvocationContext interface {
	Invocation() Invocation
	Memory() MemoryView
	Artifacts() ArtifactClient
	Capabilities() CapabilityClient
	Policy() PolicyView
}

type CapabilityGap struct {
	Capability string
	Reason     string
}
```

Actor не получает прямые database handles, NATS connection или provider credential. Это важно: application actor должен зависеть от platform interfaces, а не от инфраструктурной topology.

**Virtual actor lifecycle.**

```mermaid
sequenceDiagram
    participant C as Coordinator
    participant R as Agent Runtime
    participant DB as PostgreSQL
    participant Q as JetStream
    participant W as Runtime Worker
    participant M as Memory
    participant MCP as MCP Server

    C->>R: StartInvocation(step, idempotency_key)
    R->>DB: create invocation
    R->>DB: write outbox
    R-->>C: invocation_id

    DB->>Q: invocation.requested
    Q->>W: job

    W->>DB: acquire actor lease / claim invocation
    W->>M: build context
    W->>MCP: discover/call tools
    MCP-->>W: result

    W->>DB: persist result + artifacts + event
    DB->>Q: invocation.succeeded
    W-->>Q: ack

    Q->>C: invocation.succeeded
```

Lifecycle:

```text
DEFINED
   ↓
READY
   ↓
CLAIMED
   ↓
RUNNING
   ├── SUCCEEDED
   ├── FAILED_RETRYABLE
   ├── FAILED_FINAL
   └── CANCELED
```

Actor activation не имеет жизненно важного `OnDeactivate()` callback. Критическое состояние записывается до acknowledgement. Эта модель соответствует общей virtual actor практике: deactivation нельзя считать гарантированным событием для сохранения state. citeturn7search2

**Idempotency.**

Любой command, invocation и side-effectful tool call должен иметь idempotency key.

Минимальные unique constraints:

```sql
UNIQUE(workspace_id, command_idempotency_key)

UNIQUE(actor_id, invocation_idempotency_key)

UNIQUE(provider_account_id, external_action_idempotency_key)
```

Повторный `StartInvocation` с тем же key возвращает существующий invocation.

Для внешнего tool:

```text
before retry
    ↓
is previous result known?
    ├── yes → reuse
    └── no
         ↓
does provider support idempotency?
    ├── yes → retry same provider key
    └── no → reconcile external state before retry
```

Это обязательно из-за at-least-once delivery JetStream. citeturn0search6

**Timeouts.**

Есть три независимых timeout:

```text
Run deadline
Step timeout
Invocation/tool timeout
```

Timeout означает «runtime больше не ждет», но не доказывает, что удаленное действие не произошло. Поэтому side-effecting timeout переводится сначала в состояние `UNKNOWN_EXTERNAL_STATE`, если provider не обладает надежным idempotency/reconciliation API.

MCP также рекомендует устанавливать timeout для requests и отменять зависшие operations. citeturn6search8

**Concurrency.**

```go
type ConcurrencyPolicy struct {
	MaxParallelInvocations uint32
	SerializeByActor       bool
}
```

Defaults:

```text
Stateful actor:  max_parallel = 1
Stateless actor: configurable > 1
Run:             many READY steps may run concurrently
Workspace:       no global serialization
```

Для stateful actor runtime берет lease с token и expiry. Source of truth lease — PostgreSQL; Redis может использоваться как optimization, но не как единственное доказательство владения invocation.

Worker, потерявший lease, не имеет права commit final result без повторной проверки invocation ownership/version.

**Retry classification.**

| Ошибка | Retry |
|---|---|
| Network timeout до начала side effect | Да |
| NATS redelivery | Да, через idempotency |
| Provider 429 / temporary 5xx | Да, bounded backoff |
| Invalid tool input | Нет |
| Policy denied | Нет |
| User approval required | Не retry; WAITING_APPROVAL |
| Capability missing | Не retry; CAPABILITY_GAP |
| LLM malformed output | Ограниченный retry/revalidation |
| Unknown external side effect | Сначала reconcile |
| Deadline exceeded | Нет, если Run deadline исчерпан |

Retry policy всегда bounded. JetStream consumer configuration определяет transport redelivery, но business retry state хранится в `StepAttempt`, а не только в broker metadata.

**Coordinator state machine.**

```mermaid
stateDiagram-v2
    [*] --> Planning
    Planning --> Running

    Running --> WaitingApproval
    WaitingApproval --> Running

    Running --> Blocked
    Blocked --> Planning: Replan

    Running --> Succeeded
    Running --> Failed

    Running --> Canceling
    WaitingApproval --> Canceling
    Blocked --> Canceling

    Canceling --> Canceled
```

Step становится `READY` только если:

```text
status == PENDING
AND every dependency == SUCCEEDED
AND required capability is available
AND no policy precondition blocks it
AND Run is RUNNING
```

Запуск step выполняется одной DB transaction:

```text
SELECT/lock Step
validate current status = READY
validate Run = RUNNING
create StepAttempt
set Step = RUNNING
create ActorInvocation
write event
write outbox
COMMIT
```

PostgreSQL transaction обеспечивает all-or-nothing изменение связанных записей. citeturn3search19

**Checkpoint.**

В POS checkpoint — это committed workflow state, а не blob текущего Go stack.

После каждого transition:

```text
Run state
Step state
Attempt state
artifact references
events
outbox
```

находятся в PostgreSQL. После restart coordinator загружает записи и продолжает.

Такой подход следует главному принципу durable execution: исполнение восстанавливается из persisted history/state, а worker process не является носителем истины. Temporal использует replay event history для этой цели; POS использует более простую explicit state-machine модель. citeturn1search24turn1search12

**Compensation.**

Rollback внешнего мира невозможен. Вместо rollback используется явный compensation step.

```text
reserve_product
    compensation → cancel_reservation

create_calendar_event
    compensation → delete_calendar_event
```

Для необратимой операции:

```text
send_signed_contract
execute_trade
consume_nonrefundable_purchase
```

Step маркируется `non_compensable/pivot`. До него Coordinator должен выполнить все необходимые approvals. Saga patterns специально различают compensable, pivot и retryable operations. citeturn3search5

**Replan.**

Replan разрешается только из контролируемого состояния:

```text
Step failure
    ↓
Coordinator classifies
    ↓
RETRYABLE?
    ├── yes → retry
    └── no
         ↓
CAPABILITY/PATH recoverable?
    ├── no → Run FAILED/BLOCKED
    └── yes
         ↓
Planner.Replan()
         ↓
PlanPatch
         ↓
validate DAG
validate policies
validate budgets
         ↓
plan_version++
         ↓
resume
```

Planner получает только актуальный state, relevant artifacts и причины failure. Он не переписывает completed steps.

`PlanPatch` должен пройти deterministic validator:

```text
no cycles
all dependency IDs exist
completed steps unchanged
no duplicate step IDs
capability references valid
risk escalation detected
resource limits satisfied
```

**Memory architecture.**

Система не использует одну vector database как замену памяти.

| Layer | Содержимое | Retrieval |
|---|---|---|
| Core Profile | Критические устойчивые сведения | Всегда |
| Working Set | Текущий Run, conversation, последние relevant events | Всегда, bounded |
| Semantic | Факты/preferences/patterns | Search |
| Episodic | Сжатые истории ситуаций | Search |
| Procedural | Предпочитаемые способы работы | Search + selected always |
| Raw history | Events/items/messages | Только по необходимости |

**Core Profile** должен быть коротким и reviewable:

```text
name/timezone
important constraints
critical health/safety context
major long-term goals
strong preferences
standing user policies summary
```

Не следует автоматически помещать тысячи semantic records в prompt.

**Semantic record lifecycle.**

```text
observation/events
    ↓
Memory Builder
    ↓
candidate fact
    ↓
deduplicate / conflict detection
    ↓
provenance
    ↓
validity/confidence
    ↓
MemoryRecord
    ↓
embedding
```

Memory Builder работает асинхронно; пользовательский command не должен ждать embedding/consolidation.

**Retrieval.**

```text
Query
  ↓
structured filters
  workspace_id
  memory_kind
  validity
  permissions
  ↓
vector candidate search
  ↓
optional lexical candidates
  ↓
merge
  ↓
rank
  relevance + validity + confidence + recency
  ↓
top K
```

PostgreSQL `jsonb` подходит для вспомогательной metadata, поскольку поддерживает индексацию; GIN может использоваться для lookup по составным JSON attributes. citeturn2search0turn2search6

Embeddings хранятся через pgvector. На малом объеме следует начинать с exact nearest-neighbor queries. При подтвержденной необходимости latency/scale можно добавить HNSW; pgvector характеризует HNSW как более сильный по speed/recall trade-off, но с большими затратами памяти и более медленным build, чем IVFFlat. citeturn1search4

Минимальная table:

```sql
CREATE TABLE memory_records (
    id                uuid PRIMARY KEY,
    workspace_id      uuid NOT NULL,
    kind              smallint NOT NULL,

    subject           text NOT NULL,
    content           text NOT NULL,

    confidence        real NOT NULL,

    valid_from        timestamptz,
    valid_until       timestamptz,
    last_confirmed_at timestamptz,

    provenance        jsonb NOT NULL,
    attributes        jsonb NOT NULL DEFAULT '{}',

    embedding_model   text,
    embedding_version integer,
    embedding         vector,

    created_at        timestamptz NOT NULL,
    updated_at        timestamptz NOT NULL
);

CREATE INDEX memory_workspace_kind_idx
    ON memory_records(workspace_id, kind);
```

Размер vector column зависит от выбранной embedding model и остается открытым parameter.

**Prompt construction.**

Нормативный порядок:

```text
SYSTEM / PLATFORM RULES
        ↓
AGENT SPEC
        ↓
POLICY + PERMISSIONS + AVAILABLE CAPABILITIES
        ↓
CORE PROFILE
        ↓
CURRENT RUN / STEP
        ↓
WORKING SET
        ↓
RETRIEVED SEMANTIC / PROCEDURAL MEMORY
        ↓
RELEVANT EPISODES
        ↓
ARTIFACT SUMMARIES
        ↓
USER INPUT
        ↓
MCP TOOLS
```

Нельзя использовать:

```text
entire conversation history
+ entire memory table
+ every artifact
```

как стандартный context.

Prompt builder должен возвращать structured provenance:

```go
type PromptContext struct {
	CoreProfile  []MemoryRecord
	WorkingSet   []ContextEntry
	Memories     []MemoryRecord
	Episodes     []MemoryRecord
	Artifacts    []ArtifactExcerpt
	Capabilities []Capability
}
```

Это позволяет понимать, на основании каких records Actor принял решение.

## Security, storage and engineering lifecycle

**Action risk.**

| Level | Тип действия | Default |
|---|---|---|
| `R0` | Read-only: search, read calendar | Auto |
| `R1` | Local reversible write: note/task | Auto |
| `R2` | External reversible: create draft, calendar event | Policy-dependent |
| `R3` | Sensitive communication / financial preparation / booking | Approval by default |
| `R4` | Payment, trade, deploy code, credential changes, irreversible action | Explicit policy/approval |

Risk level относится к capability/tool, но Coordinator может повысить risk для конкретного invocation по arguments.

Например:

```text
shopping.build_cart → R1/R2
shopping.checkout   → R4

broker.get_quotes   → R0
broker.place_order  → R4

git.create_branch   → R1/R2
production.deploy   → R4
```

MCP guidance отдельно рекомендует подтверждение sensitive operations и отображение tool inputs пользователю. citeturn2search20

**Permission evaluation.**

```text
Actor
 ↓
Capability
 ↓
Workspace binding
 ↓
Policy rules
 ↓
Argument-aware risk
 ↓
ALLOW / DENY / REQUIRE_APPROVAL
```

`DENY` всегда имеет приоритет.

Approval должен быть связан с immutable digest:

```text
actor_id
tool_name
normalized_args_hash
risk_level
expires_at
```

Изменение arguments после approval инвалидирует approval.

**Credentials.**

LLM prompt не получает provider tokens.

```text
Actor
 ↓
MCP tool call
 ↓
MCP server / Provider
 ↓
Secret Manager
 ↓
external API
```

Для HTTP MCP используется authorization mechanism спецификации; stdio integrations получают credentials через контролируемое process environment, что совпадает с текущей MCP authorization specification. citeturn6search7

**Self-evolution sandbox.**

Agent не может:

```text
write running production binary
replace runtime package directly
restart control plane directly
read arbitrary host filesystem
receive deployment credentials
```

Evolution осуществляется отдельным workflow:

```mermaid
flowchart TD
    GAP[CapabilityGap] --> PLAN[Capability Development Run]
    PLAN --> CODE[Generate branch/code]
    CODE --> BUILD[Sandbox build]
    BUILD --> TEST[Test suite]
    TEST --> SEC[Security / policy validation]
    SEC --> DIFF[Capability diff]
    DIFF --> APPROVAL[Approval]
    APPROVAL --> DEPLOY[Deployment controller]
    DEPLOY --> HEALTH[Health checks]
    HEALTH --> REG[Capability Registry update]
    REG --> RESUME[Resume original Run]
```

Produced code считается untrusted artifact до окончания build/test/security/deployment process.

**Authoritative storage.**

```text
PostgreSQL
├── users
├── workspace
├── workspace_members
├── agent_specs
├── agent_instances
├── actor_invocations
├── items
├── events
├── outbox
├── runs
├── steps
├── step_dependencies
├── step_attempts
├── memories
├── artifacts
├── capabilities
├── workspace_capability_bindings
├── policies
├── approvals
├── schedules
└── provider_accounts
```

PostgreSQL является source of truth для transactional state. Его MVCC и transaction model позволяют атомарно менять несколько связанных tables; при более строгих isolation levels application должна быть готова повторять transaction после serialization failure. citeturn3search19turn3search3turn3search39

**Events.**

```sql
CREATE TABLE events (
    global_sequence  bigserial PRIMARY KEY,
    id               uuid UNIQUE NOT NULL,
    workspace_id     uuid NOT NULL,

    aggregate_type   text NOT NULL,
    aggregate_id     uuid NOT NULL,
    aggregate_version bigint NOT NULL,

    event_type       text NOT NULL,
    schema_version   integer NOT NULL,

    occurred_at      timestamptz NOT NULL,
    recorded_at      timestamptz NOT NULL DEFAULT now(),

    correlation_id   uuid,
    causation_id     uuid,
    idempotency_key  text,

    payload_type     text NOT NULL,
    payload_proto    bytea NOT NULL,

    attributes       jsonb NOT NULL DEFAULT '{}',

    UNIQUE(aggregate_type, aggregate_id, aggregate_version)
);
```

`payload_proto` является canonical serialized data. JSON representation для debugging можно создавать projection-ом; не нужно иметь две равноправные canonical payload representations.

**Outbox.**

```sql
CREATE TABLE outbox (
    id            uuid PRIMARY KEY,
    event_id      uuid NOT NULL,
    subject       text NOT NULL,
    payload       bytea NOT NULL,

    created_at    timestamptz NOT NULL DEFAULT now(),
    published_at  timestamptz,

    attempts      integer NOT NULL DEFAULT 0,
    last_error    text
);

CREATE INDEX outbox_pending_idx
ON outbox(created_at)
WHERE published_at IS NULL;
```

Publisher:

```sql
SELECT *
FROM outbox
WHERE published_at IS NULL
ORDER BY created_at
FOR UPDATE SKIP LOCKED
LIMIT 100;
```

Такой use of `SKIP LOCKED` соответствует прямо указанному PostgreSQL queue-like use case. citeturn3search2

**JetStream subject taxonomy.**

```text
pos.event.workspace.{workspace_id}.{event_type}

pos.job.actor.{shard}
pos.job.memory.{shard}
pos.job.outbound.{provider}

pos.dlq.actor
pos.dlq.memory
pos.dlq.provider
```

Не следует создавать отдельный stream/consumer на каждого Actor. Runtime использует фиксированное число partitions/shards и durable pull consumers.

Для критичных production streams следует использовать replication, например R3; NATS documentation отмечает, что трехрепличный stream способен пережить потерю одного server, в отличие от R1 stream даже внутри cluster. citeturn2search19turn2search21

Нужно мониторить:

```text
num_pending
num_ack_pending
num_redelivered
consumer processing latency
oldest pending age
DLQ count
```

`num_pending` и `num_ack_pending` означают разные failure modes и не должны объединяться в один metric. citeturn2search13

**Redis.**

Redis в v1 является optional:

```text
rate limiting
short-lived caches
best-effort distributed hints
temporary session-like UI state
```

Он не является authoritative store для workflow, actor state, approvals или idempotency records.

**S3 / MinIO.**

Object store содержит:

```text
attachments
generated files
source archives
build artifacts
large reports
datasets
```

PostgreSQL сохраняет metadata и hash. В prompts передается summary/reference, а не blob.

**Deployment boundaries.**

Bounded context не обязан равняться deployment unit.

Рекомендуемый старт:

```text
cmd/
  gateway/
  core/
  runtime/
  workers/
  mcp/
```

Где `core` может первоначально содержать Workspace, Item, EventStore, Workflow, Scheduler и Policy. Их API все равно остается разделенным на Protobuf services. После появления независимой нагрузки context можно вынести без изменения contract.

Это практичнее, чем сразу эксплуатировать 15 микросервисов.

**Monorepo.**

```text
pos/
├── cmd/
│   ├── gateway/
│   ├── core/
│   ├── runtime/
│   ├── worker/
│   └── mcp/
│
├── proto/
│   └── pos/
│       ├── common/v1/
│       ├── event/v1/
│       ├── item/v1/
│       ├── workspace/v1/
│       ├── agent/v1/
│       ├── workflow/v1/
│       ├── memory/v1/
│       ├── capability/v1/
│       ├── provider/v1/
│       ├── scheduler/v1/
│       └── system/v1/
│
├── gen/go/
│
├── internal/
│   ├── eventstore/
│   ├── workflow/
│   ├── runtime/
│   ├── memory/
│   ├── policy/
│   ├── scheduler/
│   ├── outbox/
│   ├── postgres/
│   ├── nats/
│   ├── mcp/
│   └── observability/
│
├── migrations/
├── docs/
│   ├── rfcs/
│   └── adr/
│
├── deploy/
│   └── compose/
│
├── buf.yaml
├── buf.gen.yaml
├── go.mod
└── Makefile
```

Connect рекомендует именно schema-first flow: определить Protobuf, сгенерировать Go, затем реализовать generated handlers/clients. Buf обеспечивает единый pipeline для schema discovery, lint, breaking analysis и generation. citeturn0search4turn0search21

**CI.**

На каждый pull request:

```text
buf lint
buf breaking --against '.git#branch=main'
buf generate

go test ./...
go test -race ./...
go vet ./...

migration validation
integration tests
container build
```

`buf breaking` специально сравнивает текущую Protobuf schema с выбранным baseline и обнаруживает изменения, несовместимые с clients, servers или serialized data. citeturn0search1turn0search25

**Local development.**

```text
docker compose
├── postgres + pgvector
├── nats --jetstream
├── redis
├── minio
└── optional observability
```

Application binaries могут запускаться локально через `go run` для быстрого debug.

**Proto versioning.**

Нормативно:

```text
pos.foo.v1
pos.foo.v2
```

Удаленный field number никогда не переиспользуется:

```proto
message OldMessage {
  reserved 4;
  reserved "old_name";
}
```

В `v1` допустимы additive changes. Семантически несовместимое изменение создает `v2`.

**Event versioning.**

Event name отражает семантику, schema version — representation:

```text
event_type      = pos.workflow.step_succeeded
schema_version  = 2
```

Правила:

| Изменение | Действие |
|---|---|
| Добавить optional field | Та же schema version допустима при полной backward compatibility |
| Изменить смысл field | Новая schema version |
| Изменить смысл события | Новый event type |
| Удалить старый reader | Только после окончания retention/migration |
| Старые persisted events | Никогда не rewrite in place |

Consumers должны либо понимать version, либо использовать explicit upcaster.

**Testing.**

| Уровень | Что проверяет |
|---|---|
| Unit | State transitions, validators, policy, planner parsing |
| Property | DAG invariants, idempotency, monotonic versions |
| Proto compatibility | `buf breaking` |
| Integration | PostgreSQL/NATS/Connect/MCP |
| Contract | generated RPC against real server |
| E2E | Telegram → Run → Actor → MCP → Telegram |
| Failure | kill worker между side effect и ack |
| Chaos | NATS/Postgres restart, duplicate/redelivered messages |
| Security | denied capability, expired approval, sandbox escape attempts |

Особенно важные fault tests:

```text
worker dies before tool call
worker dies during tool call
worker dies after tool call before DB commit
worker dies after DB commit before NATS ack
duplicate command
duplicate event
duplicate invocation
out-of-order nondependent events
provider timeout after external side effect
planner creates cyclic DAG
replan attempts to mutate completed step
```

**ADRs, которые должны быть приняты до production implementation:**

| ADR | Решение |
|---|---|
| ADR Go | Go — основной runtime язык |
| ADR ConnectRPC | Internal sync API |
| ADR Event Model | Hybrid domain state + immutable event log |
| ADR JetStream | Durable async transport |
| ADR Transactional Outbox | Atomic DB→bus publication |
| ADR Workflow | Explicit durable Coordinator |
| ADR Actor | Virtual identity + ephemeral worker |
| ADR MCP | Agent capability protocol |
| ADR PostgreSQL | Authoritative relational store |
| ADR pgvector | Semantic retrieval in same DB |
| ADR Artifact Storage | S3-compatible object store |
| ADR Risk Policy | Approval model |
| ADR Evolution | Generated code only through sandboxed deployment workflow |
| ADR Versioning | Proto/event compatibility rules |

## End-to-end walkthroughs and implementation baseline

**Personal workspace: утренняя routine.**

Пользователь активен в Telegram в 08:20. Правило требует отправить routine через 30 минут.

```text
telegram.message_received
        ↓
Gateway.IngestMessage
        ↓
user.activity_observed
        ↓
Scheduler
        ↓
schedule at 08:50
        ↓
workflow StartRun("morning routine")
```

Workflow:

```text
Run morning-routine
│
├── Step load_today_context
├── Step generate_checklist
└── Step deliver_checklist
```

RPC/event trace:

| Шаг | Interaction |
|---|---|
| Telegram update | `Gateway.IngestMessage()` |
| Activity persisted | Event `user.activity_observed` |
| Timer | `Scheduler.CreateSchedule()` или existing rule |
| Fire | Event `schedule.triggered` |
| Routine | `Workflow.StartRun()` |
| Context | `MemoryQuery.GetCoreProfile()` + Item queries |
| Checklist | Actor invocation |
| Delivery | `Gateway.SendMessage()` |
| User answers | `Gateway.IngestMessage()` |
| Task reconciliation | Item updates + events |
| Evening check | Scheduled reconciliation Run |

Пользователь пишет:

```text
лекарства выпил, позавтракал, зарядку не сделал
```

Actor extraction создает commands:

```text
routine.medication → completed
routine.breakfast  → completed
routine.exercise   → skipped
```

Если hygiene остается `UNKNOWN`, вечерний workflow спрашивает только о нем.

```text
EXPECTED     ACTUAL
medication   DONE
breakfast    DONE
exercise     SKIPPED(reason unknown)
hygiene      UNKNOWN
```

Coordinator может создать step:

```text
ask_reason_for_skipped_exercise
```

только если policy/routine definition требует reason и он отсутствует.

**Поручение «запиши меня к врачу».**

```mermaid
sequenceDiagram
    participant U as User
    participant G as Gateway
    participant W as Workflow
    participant P as Planner
    participant C as Coordinator
    participant A as Actors
    participant M as MCP
    participant U2 as User Approval

    U->>G: "Запиши меня к врачу"
    G->>W: StartRun(goal)
    W->>P: CreatePlan
    P-->>W: DAG

    C->>A: determine constraints
    A->>M: calendar.read

    C->>A: search doctors
    A->>M: search/provider tools

    C->>A: rank options
    A-->>C: artifact/options

    C->>U2: approval required
    U2-->>C: approve option

    C->>A: book appointment
    A->>M: booking.create

    C->>A: calendar entry
    A->>M: calendar.create_event

    C-->>U: completed
```

Plan:

```text
determine_constraints
       ↓
search_clinics
       ↓
rank_options
       ↓
approval
       ↓
book
       ↓
calendar_create
```

`book` должен иметь explicit idempotency/reconciliation semantics. Если API booking не позволяет безопасно retry, timeout переводит step в `UNKNOWN_EXTERNAL_STATE`, после чего отдельный reconciliation actor проверяет наличие бронирования.

**Project workspace.**

Goal:

> Исследовать рынок, спроектировать сервис, реализовать MVP, протестировать и задеплоить.

Planner создает DAG:

```mermaid
flowchart TD
    MR[Market Research] --> REQ[Requirements]
    COMP[Competitor Analysis] --> REQ

    REQ --> ARCH[Architecture]

    ARCH --> BE[Backend]
    ARCH --> FE[Frontend]

    BE --> TEST[Test]
    FE --> TEST

    TEST --> DEPLOY[Deploy]
    DEPLOY --> VALIDATE[Production Validation]
```

Каждый step использует Artifact, а не переписывает предыдущий результат в chat history:

```text
Market Research
  → artifact: market-report.md

Requirements
  input: market-report.md
  → artifact: requirements.md

Architecture
  input: requirements.md
  → artifact: architecture.md

Backend
  input: architecture.md
  → artifact: git commit

Test
  input: commit
  → artifact: test-report.json

Deploy
  input: tested commit
  → artifact: deployment.json
```

Пример взаимодействия:

```text
Coordinator
  → AgentRuntime.StartInvocation(ResearchActor)

ResearchActor
  → MCP search tools
  → ArtifactService

invocation_succeeded
  → Coordinator

Coordinator marks requirements READY

RequirementsActor
  → reads research artifact
  → produces requirements artifact
```

`Backend` и `Frontend` могут выполняться параллельно, поскольку DAG не требует global actor serialization.

Deployment имеет `R4`, поэтому flow:

```text
code ready
    ↓
tests pass
    ↓
deployment step READY
    ↓
Policy → REQUIRE_APPROVAL
    ↓
WAITING_APPROVAL
    ↓
user approves exact commit/environment
    ↓
deploy
```

Это показывает принципиальную роль Coordinator: LLM не должен «держать в голове», какие ветви DAG завершились, что разрешено и какой commit был approved.

**Self-evolving capability.**

Goal:

> Следить за котировками российского рынка и совершать сделки.

Capability analysis:

```text
market.quotes.read       MISSING
broker.portfolio.read    MISSING
broker.order.place       MISSING
risk.pretrade.check      MISSING
```

Первоначальный Run блокируется:

```text
Run: trading-agent
status: BLOCKED

Step: acquire_market_data
failure: CAPABILITY_NOT_FOUND
required: market.quotes.read
```

Actor возвращает typed result:

```go
Result{
	CapabilityGap: &CapabilityGap{
		Capability: "market.quotes.read",
		Reason:     "No registered capability satisfies requirement",
	},
}
```

Coordinator создает отдельный development Run:

```text
Capability Development Run
│
├── search_existing_capability
├── evaluate_existing_mcp
│
├── generate_adapter        [conditional]
├── build_in_sandbox
├── integration_test
├── security_test
├── register_candidate
├── approval
├── deploy
└── capability_healthcheck
```

Внешний Run остается:

```text
BLOCKED_ON_CAPABILITY(capability-development-run-id)
```

После успешного deployment:

```text
capability.registered
        ↓
Capability Registry
        ↓
original Coordinator notified
        ↓
required capability now AVAILABLE
        ↓
blocked Step → READY
        ↓
original Run resumes
```

Agent не выполняет:

```text
os.WriteFile("/production/runtime/main.go", ...)
exec.Command("systemctl", "restart", ...)
```

в собственном worker.

Вместо этого code является Artifact:

```text
Artifact
kind          = source_patch
sha256        = ...
source_run_id = ...
```

Build system превращает его в signed/versioned deployment artifact, после чего отдельный privileged Deployment Controller применяет rollout.

Для `broker.order.place` Capability Registry может содержать:

```text
risk = R4
permissions =
    broker.read
    broker.trade

constraints =
    max_order_value
    allowed_instruments
    trading_hours
```

Policy Engine проверяет их до передачи tool call MCP server.

Это сохраняет способность workspace развивать новые навыки, не давая reasoning process прямое право изменять собственный execution environment.

**Минимальный вертикальный slice для начала реализации** должен содержать не все RFC сразу, а полный correctness path:

```text
Telegram
   ↓
Gateway
   ↓
Workspace
   ↓
Workflow.StartRun
   ↓
Coordinator
   ↓
AgentRuntime
   ↓
MCP test server
   ↓
Artifact / Item
   ↓
Event + Outbox
   ↓
JetStream
   ↓
Coordinator
   ↓
Gateway.SendMessage
```

Первый milestone считается завершенным только если проходит recovery test:

```text
1. Start Run.
2. Actor invocation уходит в JetStream.
3. Worker начинает выполнение.
4. Worker принудительно завершается.
5. Invocation redelivered/recovered.
6. Idempotency предотвращает двойной logical result.
7. Run достигает SUCCEEDED.
8. После restart всех application processes Run и Artifact остаются доступны.
```

После этого порядок реализации:

```text
domain + migrations
        ↓
EventStore + outbox
        ↓
ConnectRPC infrastructure
        ↓
Workflow state machine
        ↓
AgentRuntime worker
        ↓
MCP client integration
        ↓
Memory retrieval
        ↓
Gateway / Telegram
        ↓
Planner
        ↓
Scheduler
        ↓
Policy / approvals
        ↓
self-evolution workflow
```

**Открытые параметры, которые RFC намеренно не фиксирует:**

| Параметр | Когда принимать решение |
|---|---|
| LLM provider/model | При реализации Agent Runtime |
| Embedding model/dimension | При Memory benchmark |
| HNSW vs exact vector search | После измерения corpus/latency |
| Конкретный secret manager | Перед staging deployment |
| Максимальный prompt budget | После выбора моделей |
| Exact JetStream shard count | Load test |
| Artifact retention | Product/privacy policy |
| Event retention/archive | Operational/privacy requirements |
| Отдельные service deployables | После появления независимых scaling/security requirements |
| Kubernetes | Не требуется для initial implementation |
| Temporal вместо собственного Coordinator | Пересмотреть после реализации первого сложного durable workflow |

Итоговая implementation boundary должна оставаться простой:

```text
ConnectRPC = synchronous service contracts

JetStream  = durable asynchronous delivery

Postgres   = authoritative state + event/outbox history

Coordinator = deterministic durable execution

Planner    = nondeterministic plan generation

Actor      = isolated specialist execution

MCP        = capability/tool/resource boundary

Memory     = retained knowledge, not application state

S3/MinIO   = durable artifacts

Policy     = authority over side effects
```

Это разделение покрывает персональный assistant, автономный project workspace и контролируемое развитие новых capabilities одной runtime-моделью, без необходимости превращать Planner, Telegram, MCP или LLM context в центральное хранилище состояния.
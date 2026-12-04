# Local deployment

`compose/docker-compose.yml` builds and starts the complete token-free development topology:

| Service | Image | Ports | Purpose |
|---|---|---|---|
| PostgreSQL | `pgvector/pgvector:pg17` | `5432` | authoritative state and vector extension |
| NATS | `nats:2.11-alpine` | `4222`, `8222` | JetStream jobs/events and monitoring |
| MinIO | pinned MinIO release | `9000`, `9001` | S3-compatible artifact data and console |
| Integrations | local image | `8085` | clearly labelled mock Calendar/Gmail/browser/TBank MCP contracts |
| Core | local image | `8080` | durable Workflow control plane |
| Gateway | local image | `8081` | five distinct dev bot routes and optional Telegram routes |
| Runtime | local image | `8082` | outbox and proactive schedules |
| Worker | local image | `8083` | actor invocation execution |

Start it with:

```bash
cp .env.example .env
make compose-up
make smoke
```

The Compose stack sets `POS_DEV_GATEWAY_ENABLED=true`, so token-free requests can be posted to `/dev/messages/{bot_id}` and outbound messages inspected at `/dev/outbox`. This path uses the same trusted actor routes, workflow engine, worker, artifacts, and notifications as Telegram. It is not mounted unless explicitly enabled and must be disabled in cloud deployments.

The stack uses development credentials, single replicas, plaintext published ports, and named local volumes. It is not a production manifest. Production needs external secret injection, TLS, restricted networks, PostgreSQL backup/restore, versioned object storage, and replicated JetStream. See `yandex-cloud/` for the webhook edge template.

For real Telegram use from a laptop without a public endpoint, use `make compose-local-telegram-up`. It overlays `compose/docker-compose.local-telegram.yml`, disables the token-free dev transport, deletes existing Telegram webhooks, and uses long polling while the laptop runs. See `../docs/telegram.md` for the transition back to cloud webhooks.

`compose/docker-compose.cloud.yml` is the one-VM Yandex Cloud alpha topology. It reads the ignored root `.env` through `docker compose --env-file .env`, requires cloud secrets and the Telegram user allowlist, disables `/dev/*`, and publishes only Gateway port `8081` for a VPC-connected API Gateway. `make compose-cloud-up` pulls the public infrastructure images, builds its shared application image locally with Docker BuildKit, then starts services without trying to pull that private image from a registry or requiring the optional Compose Buildx plugin.

The three current up migrations run automatically only for a new PostgreSQL volume. Do not delete a volume merely to apply a schema change; execute the new ordered migration against the existing database instead.

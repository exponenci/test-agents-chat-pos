# Local deployment

`compose/docker-compose.yml` starts development dependencies only:

| Service | Image | Ports | Purpose |
|---|---|---|---|
| PostgreSQL | `pgvector/pgvector:pg17` | `5432` | authoritative state and vector extension |
| NATS | `nats:2.11-alpine` | `4222`, `8222` | JetStream jobs/events and monitoring |
| MinIO | pinned MinIO release | `9000`, `9001` | S3-compatible artifact data and console |

Start it with:

```bash
cp .env.example .env
docker compose --env-file .env -f deploy/compose/docker-compose.yml up -d
```

The current Compose file uses development credentials, single replicas, plaintext ports, and named local volumes. It does not start POS Go services and is not a production manifest. Production needs external secret injection, TLS, restricted networks, PostgreSQL backup/restore, versioned object storage, and a replicated JetStream configuration.

The initial migration runs automatically only for a new PostgreSQL volume. Do not delete a volume merely to apply a schema change; add and execute an ordered migration instead.

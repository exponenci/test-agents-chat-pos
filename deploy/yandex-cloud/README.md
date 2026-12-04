# Yandex Cloud webhook edge

`api-gateway.openapi.yaml` is a token-free API Gateway specification for the Telegram edge. Replace `REPLACE_WITH_VM_INTERNAL_IP` with the VM's internal VPC IPv4 address, then attach API Gateway to the same VPC network. The catch-all path preserves each configured bot suffix and forwards all original headers, including `X-Telegram-Bot-Api-Secret-Token`.

Create the API Gateway from the rendered specification, copy its generated `*.apigw.yandexcloud.net` origin into `POS_PUBLIC_GATEWAY_URL`, then run `make telegram-webhooks` only after real bot tokens and independent webhook secrets are installed. Go commands do not load `.env` themselves, so on the VM export it first:

```bash
set -a; source .env; set +a
make telegram-webhooks
```

The initial recommended backend is one Compute VM running the complete cloud Compose stack:

```bash
make compose-cloud-up
```

The command pulls only the public infrastructure images, builds the shared application image locally with Docker BuildKit, then starts the stack without pulling `agents-chat-pos:cloud` from a registry. It does not depend on the optional Compose Buildx plugin. It reads secrets from the ignored root `.env`, forces `POS_DEV_GATEWAY_ENABLED=false`, requires a provider-user allowlist, and publishes only Gateway port `8081`. Set the VM security group to permit TCP 8081 only from the VPC-connected API Gateway and keep SSH restricted to an operator address. Keep ports 5432, 4222, 8080, 8082, 8083, 8085, 9000, and 9001 private. The cloud Compose file requires `POS_POSTGRES_PASSWORD`, `POS_ARTIFACT_ACCESS_KEY`, `POS_ARTIFACT_SECRET_KEY`, `POS_INTERNAL_AUTH_TOKEN`, and `POS_ALLOWED_PROVIDER_USER_IDS`; use URL-safe values such as `openssl rand -hex 32` for generated secrets.

The VM also requires outbound TCP 443 access to `api.telegram.org`; this is necessary for startup verification and sending messages. Configure security-group egress (and NAT when applicable), then verify `curl -4 -fsS --connect-timeout 5 --max-time 15 -o /dev/null https://api.telegram.org/` succeeds before enabling Gateway.

Move PostgreSQL to Managed PostgreSQL, artifacts to Object Storage, and secrets to Lockbox after the alpha path is stable. Managed PostgreSQL must have `pgcrypto` and `pgvector` enabled during provisioning; it does not permit application migrations to manage extensions with `CREATE EXTENSION`.

Do not expose the token-free `/dev/*` endpoints in cloud deployments: set `POS_DEV_GATEWAY_ENABLED=false`.

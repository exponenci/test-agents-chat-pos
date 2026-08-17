# Yandex Cloud webhook edge

`api-gateway.openapi.yaml` is a token-free API Gateway specification for the Telegram edge. Replace `REPLACE_WITH_PUBLIC_OR_PRIVATE_GATEWAY_ORIGIN` with the HTTPS origin of the VM/load balancer that exposes only `cmd/gateway`. The catch-all path preserves each configured bot suffix and forwards all original headers, including `X-Telegram-Bot-Api-Secret-Token`.

Create the API Gateway from the rendered specification, copy its generated `*.apigw.yandexcloud.net` origin into `POS_PUBLIC_GATEWAY_URL`, then run `make telegram-webhooks` only after real bot tokens and independent webhook secrets are installed.

The initial recommended backend is one Compute VM running the Compose stack. Keep ports 5432, 4222, 8080, 8082, 8083, 8085, 9000, and 9001 private; only the Gateway backend should be reachable from API Gateway. Move PostgreSQL to Managed PostgreSQL, artifacts to Object Storage, and secrets to Lockbox after the alpha path is stable. Managed PostgreSQL must have `pgcrypto` and `pgvector` enabled during provisioning; it does not permit application migrations to manage extensions with `CREATE EXTENSION`.

Do not expose the token-free `/dev/*` endpoints in cloud deployments: set `POS_DEV_GATEWAY_ENABLED=false`.

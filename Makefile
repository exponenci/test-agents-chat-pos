.PHONY: tools generate lint build test vet demo bootstrap telegram-webhooks compose-up compose-down compose-logs compose-local-telegram-up compose-local-telegram-down compose-local-telegram-logs compose-cloud-up compose-cloud-down compose-cloud-logs smoke migrate integration

# Install the exact Protobuf generators used by CI. Buf is installed separately.
tools:
	go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.6
	go install connectrpc.com/connect/cmd/protoc-gen-connect-go@v1.18.1

# Regenerate committed Go bindings from the authoritative api/ schemas.
generate:
	buf generate

# Validate Protobuf style and package conventions.
lint:
	buf lint

# Compile every command and package.
build:
	go build ./...

# Run deterministic unit and in-process adapter tests.
test:
	go test ./...

# Run tests that use real PostgreSQL/JetStream when POS_TEST_* URLs are set.
integration:
	go test -tags=integration ./test/integration -v

# Run Go's correctness-oriented static analysis.
vet:
	go vet ./...

# Execute the token-free in-memory morning-routine scenario.
demo:
	go run ./cmd/demo

# Create the configured local workspace and versioned persona/actor records.
bootstrap:
	go run ./cmd/bootstrap

# Verify bot tokens and register every configured HTTPS webhook.
telegram-webhooks:
	go run ./cmd/telegram-admin

# Build and start the complete token-free development stack.
compose-up:
	docker-compose -f deploy/compose/docker-compose.yml up -d --build

compose-down:
	docker-compose -f deploy/compose/docker-compose.yml down

compose-logs:
	docker-compose -f deploy/compose/docker-compose.yml logs -f core gateway worker runtime integrations

# Run the complete stack on a laptop using real Telegram bots via long polling.
# It disables webhooks and needs bot tokens plus POS_ALLOWED_PROVIDER_USER_IDS.
compose-local-telegram-up:
	docker compose --env-file .env -f deploy/compose/docker-compose.yml -f deploy/compose/docker-compose.local-telegram.yml pull postgres nats minio
	DOCKER_BUILDKIT=1 docker build -t agents-chat-pos:local .
	docker compose --env-file .env -f deploy/compose/docker-compose.yml -f deploy/compose/docker-compose.local-telegram.yml up -d --no-build --pull never

compose-local-telegram-down:
	docker compose --env-file .env -f deploy/compose/docker-compose.yml -f deploy/compose/docker-compose.local-telegram.yml down

compose-local-telegram-logs:
	docker compose --env-file .env -f deploy/compose/docker-compose.yml -f deploy/compose/docker-compose.local-telegram.yml logs -f core gateway worker runtime integrations

# Run on a cloud VM from the repository root. It requires the ignored .env
# file to contain the cloud-required credentials and admission allowlist.
compose-cloud-up:
	docker compose --env-file .env -f deploy/compose/docker-compose.cloud.yml pull postgres nats minio
	DOCKER_BUILDKIT=1 docker build -t agents-chat-pos:cloud .
	docker compose --env-file .env -f deploy/compose/docker-compose.cloud.yml up -d --no-build --pull never

compose-cloud-down:
	docker compose --env-file .env -f deploy/compose/docker-compose.cloud.yml down

compose-cloud-logs:
	docker compose --env-file .env -f deploy/compose/docker-compose.cloud.yml logs -f core gateway worker runtime integrations

smoke:
	./scripts/smoke-dev.sh

# Bootstrap a fresh external database. This is not an incremental migration runner.
migrate:
	psql "$${POS_DATABASE_URL:?POS_DATABASE_URL is required}" -v ON_ERROR_STOP=1 -f migrations/000001_init.up.sql
	psql "$${POS_DATABASE_URL:?POS_DATABASE_URL is required}" -v ON_ERROR_STOP=1 -f migrations/000002_conversations_personas.up.sql
	psql "$${POS_DATABASE_URL:?POS_DATABASE_URL is required}" -v ON_ERROR_STOP=1 -f migrations/000003_runtime_hardening.up.sql

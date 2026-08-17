.PHONY: tools generate lint build test vet demo compose-up compose-down migrate integration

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

# Manage development dependencies; POS services are started separately.
compose-up:
	docker compose -f deploy/compose/docker-compose.yml up -d

compose-down:
	docker compose -f deploy/compose/docker-compose.yml down

# Bootstrap a fresh external database. This is not an incremental migration runner.
migrate:
	psql "$${POS_DATABASE_URL:?POS_DATABASE_URL is required}" -v ON_ERROR_STOP=1 -f migrations/000001_init.up.sql

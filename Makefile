BINARY     := gobench
CMD        := ./cmd/gobench
BUILD_FLAGS := -trimpath -ldflags="-s -w"

POSTGRES_DSN    ?= postgres://gobench:gobench@localhost:5432/gobench?sslmode=disable
REDIS_DSN       ?= redis://localhost:6379/1
CLICKHOUSE_DSN  ?= clickhouse://gobench:gobench@localhost:9000/gobench

.PHONY: all build test integration-test lint vet clean docker-up docker-down

all: build

## build: compile the gobench binary
build:
	go build $(BUILD_FLAGS) -o $(BINARY) $(CMD)

## test: run all unit tests (integration tests are skipped)
test:
	go test -race -timeout 120s ./...

## integration-test: run integration tests against live Docker containers
integration-test:
	POSTGRES_DSN="$(POSTGRES_DSN)" \
	REDIS_DSN="$(REDIS_DSN)" \
	CLICKHOUSE_DSN="$(CLICKHOUSE_DSN)" \
	  go test -v -race -timeout 300s ./internal/adapter/ -run "TestPostgres|TestRedis|TestClickHouse"

## vet: run go vet on all packages
vet:
	go vet ./...

## lint: run golangci-lint (install: https://golangci-lint.run/usage/install/)
lint:
	golangci-lint run ./...

## clean: remove the built binary and result files
clean:
	rm -f $(BINARY)
	rm -rf results/

## docker-up: start all benchmark database containers
docker-up:
	docker compose up -d

## docker-down: stop and remove all benchmark containers
docker-down:
	docker compose down

## help: list available targets
help:
	@grep -E '^##' Makefile | sed 's/## /  /'

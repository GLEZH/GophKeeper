-include .env.dev

COVERAGE_FILE = coverage.out
COVERAGE_PACKAGES = ./internal/...,./cmd/...
COVERAGE_MIN = 70
BUILD_VERSION ?= $(shell git describe --tags --always --dirty)
BUILD_DATE ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
BUILD_COMMIT ?= $(shell git rev-parse --short HEAD)
BUILD_LDFLAGS = -X main.buildVersion=$(BUILD_VERSION) -X main.buildDate=$(BUILD_DATE) -X main.buildCommit=$(BUILD_COMMIT)

DB_HOST ?= localhost
DB_PORT ?= 5432
DB_USER ?= gophkeeper
DB_PASSWORD ?= gophkeeper
DB_TABLE_NAME ?= gophkeeper
DB_SSLMODE ?= disable
DATABASE_URI ?= postgres://$(DB_USER):$(DB_PASSWORD)@$(DB_HOST):$(DB_PORT)/$(DB_TABLE_NAME)?sslmode=$(DB_SSLMODE)
TEST_DATABASE_URI ?= $(DATABASE_URI)

export RUN_ADDRESS
export DB_HOST
export DB_PORT
export DB_USER
export DB_PASSWORD
export DB_TABLE_NAME
export DB_SSLMODE
export AUTH_SECRET

develop:
	go mod download

proto:
	go generate ./api

build-dev:
	mkdir -p bin
	go build -o ./bin/gophkeeper-server ./cmd/server
	go build -o ./bin/gophkeeper ./cmd/client

build:
	mkdir -p bin
	go build -ldflags "$(BUILD_LDFLAGS)" -o ./bin/gophkeeper-server ./cmd/server
	go build -ldflags "$(BUILD_LDFLAGS)" -o ./bin/gophkeeper ./cmd/client

build-client:
	mkdir -p bin
	GOOS=linux GOARCH=amd64 go build -ldflags "$(BUILD_LDFLAGS)" -o ./bin/gophkeeper-linux-amd64 ./cmd/client
	GOOS=windows GOARCH=amd64 go build -ldflags "$(BUILD_LDFLAGS)" -o ./bin/gophkeeper-windows-amd64.exe ./cmd/client
	GOOS=darwin GOARCH=amd64 go build -ldflags "$(BUILD_LDFLAGS)" -o ./bin/gophkeeper-darwin-amd64 ./cmd/client
	GOOS=darwin GOARCH=arm64 go build -ldflags "$(BUILD_LDFLAGS)" -o ./bin/gophkeeper-darwin-arm64 ./cmd/client

cert:
	mkdir -p certs
	cd certs && go run "$$(go env GOROOT)/src/crypto/tls/generate_cert.go" --host localhost,127.0.0.1 --ecdsa-curve P256

local:
	docker compose -f docker-compose.dev.yml up --force-recreate --build

local-down:
	docker compose -f docker-compose.dev.yml down

migrate:
	go run ./cmd/migrate -d "$(DATABASE_URI)" up

# Unit tests, database tests run only when TEST_DATABASE_URI is set in the environment
test:
	go test -race -count=1 ./...

# All tests against the database of make local
test-integration:
	TEST_DATABASE_URI="$(TEST_DATABASE_URI)" go test -race -count=1 ./...

test-ci:
	TEST_DATABASE_URI="$(TEST_DATABASE_URI)" go test -race -coverpkg=$(COVERAGE_PACKAGES) -coverprofile=$(COVERAGE_FILE) -covermode=atomic -count=1 ./...
	go tool cover -func=$(COVERAGE_FILE) | tail -n 1
	@coverage=$$(go tool cover -func=$(COVERAGE_FILE) | awk '/^total:/ {gsub("%", "", $$3); print $$3}'); awk -v coverage="$$coverage" 'BEGIN {if (coverage < $(COVERAGE_MIN)) {printf "coverage %.1f%% is below $(COVERAGE_MIN)%%\n", coverage; exit 1}}'

staticlint:
	go run ./cmd/staticlint ./...

run:
	go run ./cmd/server

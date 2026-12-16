-include .env.dev

COVERAGE_FILE = coverage.out
COVERAGE_PACKAGES = ./internal/...,./cmd/...
COVERAGE_MIN = 70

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
export DATABASE_URI
export TEST_DATABASE_URI
export AUTH_SECRET

develop:
	go mod download

proto:
	go generate ./api

local:
	docker compose -f docker-compose.dev.yml up --force-recreate --build

local-down:
	docker compose -f docker-compose.dev.yml down

migrate:
	go run ./cmd/migrate -d "$(DATABASE_URI)" up

test:
	go test -race -count=1 ./...

test-ci:
	go test -race -coverpkg=$(COVERAGE_PACKAGES) -coverprofile=$(COVERAGE_FILE) -covermode=atomic -count=1 ./...
	go tool cover -func=$(COVERAGE_FILE) | tail -n 1
	@coverage=$$(go tool cover -func=$(COVERAGE_FILE) | awk '/^total:/ {gsub("%", "", $$3); print $$3}'); awk -v coverage="$$coverage" 'BEGIN {if (coverage < $(COVERAGE_MIN)) {printf "coverage %.1f%% is below $(COVERAGE_MIN)%%\n", coverage; exit 1}}'

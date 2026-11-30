VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
LDFLAGS := -X github.com/Vllad3/tripgo-avito/internal/infra/telemetry.Version=$(VERSION)

include .env.example
-include .env
export

.PHONY: run generate migrate migrate-down test lint test-integration

run:
	go run -ldflags "$(LDFLAGS)" ./cmd/service

test:
	go test -race -coverprofile=coverage.out ./...
	@go test -race -coverprofile=coverage_required.out ./internal/domain/... ./internal/usecase/...
	@echo "=== Покрытие domain + usecase (требование >= 50%) ==="
	@go tool cover -func=coverage_required.out | tail -n 1
	@echo "=== Общее покрытие проекта ==="
	@go tool cover -func=coverage.out | tail -n 1
	@rm coverage_required.out

test-integration:
	go test -race -count=2 -tags=integration ./internal/repository/...

generate:
	go tool oapi-codegen \
		-generate types,chi-server,spec \
		-include-operation-ids createTrip,getTrip,finishTrip,createTripPosition,listTripPositions,health,ready \
		-package api \
		-o internal/generated/api.gen.go \
		contracts/openapi/trip-service.openapi.yaml
	go generate ./...

migrate:
	@GOOSE_DRIVER=postgres GOOSE_DBSTRING="$(DATABASE_URL)" go tool goose -dir migrations up

migrate-down:
	@GOOSE_DRIVER=postgres GOOSE_DBSTRING="$(DATABASE_URL)" go tool goose -dir migrations down

lint:
	@golangci-lint run --build-tags integration ./...
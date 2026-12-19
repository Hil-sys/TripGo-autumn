ifneq (,$(wildcard .env))
    include .env
    export
endif

DATABASE_URL ?= postgres://tripgo:tripgo@localhost:5432/tripgo?sslmode=disable
MIGRATIONS_DIR ?= migrations

.PHONY: all build run migrate migrate-down generate test test-integration lint clean

all: lint test build

# Сборка бинарника сервиса
build:
	go build -v -o bin/trip-service ./cmd/trip-service

# Локальный запуск сервиса
run:
	go run ./cmd/trip-service

# Применение миграций базы данных
migrate:
	goose -dir $(MIGRATIONS_DIR) postgres "$(DATABASE_URL)" up

# Откат последней миграции
migrate-down:
	goose -dir $(MIGRATIONS_DIR) postgres "$(DATABASE_URL)" down

# Вся кодогенерация проекта (OpenAPI, Protobuf и mockgen)
generate:
	go tool oapi-codegen \
		-generate types,chi-server \
		-package api \
		-o internal/generated/api.gen.go \
		contracts/openapi/trip-service.openapi.yaml
	protoc \
		--plugin=protoc-gen-go=$$(go tool -n protoc-gen-go) \
		--plugin=protoc-gen-go-grpc=$$(go tool -n protoc-gen-go-grpc) \
		--go_out=internal/generated --go_opt=paths=source_relative \
		--go-grpc_out=internal/generated --go-grpc_opt=paths=source_relative \
		-I contracts/proto \
		contracts/proto/trip/v1/trip_service.proto
	protoc \
		--plugin=protoc-gen-go=$$(go tool -n protoc-gen-go) \
		--plugin=protoc-gen-go-grpc=$$(go tool -n protoc-gen-go-grpc) \
		--go_out=internal/generated --go_opt=paths=source_relative --go_opt=Mpush/v1/push.proto=github.com/Hil-sys/TripGo-autumn/internal/generated/push/v1 \
		--go-grpc_out=internal/generated --go-grpc_opt=paths=source_relative --go-grpc_opt=Mpush/v1/push.proto=github.com/Hil-sys/TripGo-autumn/internal/generated/push/v1 \
		-I contracts/proto \
		contracts/proto/push/v1/push.proto
	go generate ./...

# Запуск unit-тестов с детектором гонок, повторным прогоном и печатью покрытия domain/usecase
test:
	go test -v -race -count=2 -coverprofile=coverage.out -coverpkg=./internal/domain/...,./internal/usecase/... ./...
	@echo "=== Total coverage for internal/domain and internal/usecase ==="
	@go tool cover -func=coverage.out | grep total

# Запуск интеграционных тестов с реальной базой данных PostgreSQL
test-integration:
	go test -v -race -count=1 -tags=integration ./internal/repository/trip/...


# Статический анализ кода через golangci-lint
lint:
	golangci-lint run ./...

# Очистка артефактов сборки
clean:
	rm -rf bin/ coverage.out
	
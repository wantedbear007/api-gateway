BINARY     := gateway
CMD        := ./cmd/gateway/main.go
BUILD_DIR  := ./bin
CONFIG     := configs/config.yaml
IMAGE      := api-gateway
TAG        := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

.PHONY: all run build test lint docker docker-compose clean tidy vet generate

all: build

## Run the gateway locally (hot-reload via air if installed)
run:
	@if command -v air > /dev/null 2>&1; then \
		air -c .air.toml; \
	else \
		go run $(CMD) --config $(CONFIG); \
	fi

## Build the binary
build:
	@mkdir -p $(BUILD_DIR)
	CGO_ENABLED=0 go build \
		-ldflags="-s -w -X main.version=$(TAG)" \
		-o $(BUILD_DIR)/$(BINARY) $(CMD)
	@echo "✅  Built $(BUILD_DIR)/$(BINARY)"

## Run all tests
test:
	go test -race -count=1 -timeout 60s ./...

## Run tests with coverage
test-cover:
	go test -race -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out -o coverage.html
	@echo "✅  Coverage report at coverage.html"

## Lint (requires golangci-lint)
lint:
	@if command -v golangci-lint > /dev/null 2>&1; then \
		golangci-lint run ./...; \
	else \
		echo "golangci-lint not found – install via https://golangci-lint.run/usage/install/"; \
		go vet ./...; \
	fi

## Vet only
vet:
	go vet ./...

## Tidy dependencies
tidy:
	go mod tidy

## Build Docker image
docker:
	docker build -f deployments/docker/Dockerfile -t $(IMAGE):$(TAG) -t $(IMAGE):latest .

## Start full stack (gateway + redis + prometheus + grafana)
docker-compose:
	docker compose -f deployments/docker/docker-compose.yml up --build

## Stop docker-compose stack
docker-down:
	docker compose -f deployments/docker/docker-compose.yml down

## Clean build artifacts
clean:
	rm -rf $(BUILD_DIR) coverage.out coverage.html

## Generate mocks (requires mockgen)
generate:
	go generate ./...

## Install dev tools
tools:
	go install github.com/cosmtrek/air@latest
	go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest

## Print help
help:
	@grep -E '^##' Makefile | sed 's/## //'

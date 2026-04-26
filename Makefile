VERSION  ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
COMMIT   ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo "none")
DATE     ?= $(shell date -u +"%Y-%m-%dT%H:%M:%SZ")
LDFLAGS  := -s -w \
            -X main.version=$(VERSION) \
            -X main.commit=$(COMMIT) \
            -X main.date=$(DATE)

BINARY   := mongodb-exporter
IMAGE    := ghcr.io/prom-mongodb/mongodb-exporter

.PHONY: all build clean test lint docker-build docker-push up down logs

all: build

## Build binary for the local platform
build:
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/$(BINARY) .

## Run all unit tests
test:
	go test -v -race ./...

## Lint (requires golangci-lint)
lint:
	golangci-lint run ./...

## Build Docker image
docker-build:
	docker build \
	  --build-arg VERSION=$(VERSION) \
	  --build-arg COMMIT=$(COMMIT) \
	  --build-arg DATE=$(DATE) \
	  -t $(IMAGE):$(VERSION) \
	  -t $(IMAGE):latest .

## Push Docker image
docker-push: docker-build
	docker push $(IMAGE):$(VERSION)
	docker push $(IMAGE):latest

## Start the full observability stack (MongoDB + Exporter + Prometheus + Grafana)
up:
	docker compose up -d --build
	@echo ""
	@echo "Stack started:"
	@echo "  MongoDB   → mongodb://root:rootpassword@localhost:27017"
	@echo "  Exporter  → http://localhost:9216/metrics"
	@echo "  Prometheus→ http://localhost:9090"
	@echo "  Grafana   → http://localhost:3000  (admin / admin)"

## Stop the stack
down:
	docker compose down

## Tail all logs
logs:
	docker compose logs -f

## Tail only exporter logs
exporter-logs:
	docker compose logs -f mongodb-exporter

## Quick scrape of the /metrics endpoint
scrape:
	curl -s http://localhost:9216/metrics | head -80

## go mod tidy
tidy:
	go mod tidy

clean:
	rm -rf bin/

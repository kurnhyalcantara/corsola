BINARY := corsola
CONFIG ?= config/config.yaml
COMPOSE := docker compose -f deployment/docker-compose.yaml

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --verify --short HEAD 2>/dev/null || echo none)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)

LDFLAGS := -s -w \
	-X main.buildVersion=$(VERSION) \
	-X main.buildCommit=$(COMMIT) \
	-X main.buildDate=$(DATE)

.PHONY: build run test lint proto-update docker-build compose-up compose-down tidy rename

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/$(BINARY) ./cmd/server

run:
	go run ./cmd/server serve --config $(CONFIG)

test:
	go test -race -cover ./...

lint:
	golangci-lint run ./...

proto-update:
	@test -n "$(PROBOPASS_VERSION)" || { echo "usage: make proto-update PROBOPASS_VERSION=v0.1.0-alpha1"; exit 1; }
	go get github.com/kurnhyalcantara/probopass@$(PROBOPASS_VERSION)
	go mod tidy

docker-build:
	BUILD_VERSION=$(VERSION) BUILD_COMMIT=$(COMMIT) BUILD_DATE=$(DATE) $(COMPOSE) build

compose-up: docker-build
	$(COMPOSE) up -d --wait

compose-down:
	$(COMPOSE) down

tidy:
	go mod tidy

rename:
	@echo "$(NAME)" | grep -Eq '^[a-z][a-z0-9-]*$$' || { echo "usage: make rename NAME=identity"; exit 1; }
	@grep -rlI --exclude-dir=.git --exclude-dir=bin $(BINARY) . | xargs perl -pi -e 's/$(BINARY)/$(NAME)/g'
	@echo "renamed $(BINARY) to $(NAME)"

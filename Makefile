GO ?= /Users/aleksandrsemenov/sdk/go1.26.3/bin/go
ARCH ?= $(shell uname -m | sed 's/x86_64/amd64/;s/arm64/arm64/')

.PHONY: test build build-linux up-local down-local up-full spec-validate tui

tui: build
	CONTROL_PLANE_URL=$${CONTROL_PLANE_URL:-http://127.0.0.1:8799} \
	CONTROL_PLANE_TOKEN=$${CONTROL_PLANE_TOKEN:-sdd-admin-change-me} \
	./bin/ctx tui --dir .

test:
	$(GO) vet ./...
	$(GO) test -race ./...

spec-validate:
	$(GO) run ./cmd/ctx spec validate --dir .

build:
	mkdir -p bin
	$(GO) build -trimpath -ldflags="-s -w" -o bin/control-plane ./cmd/control-plane
	$(GO) build -trimpath -ldflags="-s -w" -o bin/harnessd ./cmd/harnessd
	$(GO) build -trimpath -ldflags="-s -w" -o bin/harness-hook ./cmd/harness-hook
	$(GO) build -trimpath -ldflags="-s -w" -o bin/ctx ./cmd/ctx

build-linux:
	mkdir -p .runtime/linux-bin
	CGO_ENABLED=0 GOOS=linux GOARCH=$(ARCH) $(GO) build -trimpath -ldflags="-s -w" -o .runtime/linux-bin/control-plane ./cmd/control-plane

up-local: build build-linux
	docker compose -f deploy/docker/docker-compose.local.yml up -d --build

down-local:
	docker compose -f deploy/docker/docker-compose.local.yml down

up-full:
	cd deploy/docker && ([ -f .env ] || cp .env.example .env) && docker compose up -d --build

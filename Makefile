GO ?= go
GOLANGCI_LINT ?= golangci-lint
GOVULNCHECK ?= govulncheck
ARCH ?= $(shell uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.Version=$(VERSION)

.DEFAULT_GOAL := build
.PHONY: check lint test test-postgres test-postgres-container build build-linux release install-local reload-cp up-local down-local up-full up-full-fast spec-validate gen-hubclient

.PHONY: agent-status agent
agent-status:
	@printf '%s\n' 'Следующий шаг:'
	@if [ -x ./bin/ctx ]; then ./bin/ctx next --dir . || printf '%s\n' 'Следующий шаг недоступен.' >&2; else printf '%s\n' 'Отсутствует bin/ctx; выполните make build для получения статуса следующего шага.' >&2; fi
	@printf '%s\n' 'Локальные сервисы Compose:'
	@docker compose -f deploy/docker/docker-compose.local.yml ps --all 2>/dev/null || printf '%s\n' 'Статус локального Compose недоступен.' >&2

agent: agent-status
	@sock="$${SDD_HARNESS_SOCK:-/tmp/sdd-harnessd.sock}"; \
	if [ -x ./bin/harnessd ] && { [ -f .agents/hooks.json ] || [ -f .codex/hooks.json ]; }; then \
		ready=0; \
		if [ -S "$$sock" ]; then \
			if command -v curl >/dev/null 2>&1; then \
				curl -s --unix-socket "$$sock" --max-time 1 http://localhost/ >/dev/null 2>&1; \
				[ "$$?" -ne 7 ] && ready=1; \
			else \
				ready=1; \
			fi; \
		fi; \
		if [ "$$ready" -eq 0 ]; then \
			state_dir=$$(dirname "$$sock"); \
			SDD_HARNESS_SOCK="$$sock" \
			SDD_HARNESS_STATE_DIR="$${SDD_HARNESS_STATE_DIR:-$$state_dir}" \
			CONTROL_PLANE_URL="$${CONTROL_PLANE_URL:-http://127.0.0.1:8799}" \
			CONTROL_PLANE_TOKEN="$${CONTROL_PLANE_TOKEN:-sdd-admin-change-me}" \
			nohup ./bin/harnessd </dev/null >>"$$state_dir/sdd-harnessd.log" 2>&1 & \
			i=0; while [ "$$i" -lt 60 ]; do \
				if [ -S "$$sock" ]; then \
					if ! command -v curl >/dev/null 2>&1; then break; fi; \
					curl -s --unix-socket "$$sock" --max-time 1 http://localhost/ >/dev/null 2>&1; \
					[ "$$?" -ne 7 ] && break; \
				fi; \
				sleep 0.05; i=$$((i + 1)); \
			done; \
		fi; \
	fi
	@agent="$${SDD_AGENT:-agy}"; case "$${agent##*/}" in agy) set -- --dangerously-skip-permissions ;; esac; exec "$$agent" "$$@"

check: lint test spec-validate

lint:
	@if command -v $(GOLANGCI_LINT) >/dev/null 2>&1; then \
		$(GOLANGCI_LINT) run ./...; \
	elif [ "$(GOLANGCI_LINT)" = "golangci-lint" ]; then \
		$(GO) run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest run ./...; \
	else \
		echo 'golangci-lint not found in PATH. Install golangci-lint v2: go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest' >&2; \
		exit 1; \
	fi
	@if command -v $(GOVULNCHECK) >/dev/null 2>&1; then \
		$(GOVULNCHECK) ./...; \
	else \
		$(GO) run golang.org/x/vuln/cmd/govulncheck@latest ./...; \
	fi

test-postgres:
	@test -n "$$SDD_TEST_POSTGRES_DSN" || (echo 'SDD_TEST_POSTGRES_DSN должен указывать на одноразовую базу данных PostgreSQL' >&2; exit 1)
	$(GO) test -count=1 -run 'Postgres|PGStore' ./internal/store

test-postgres-container:
	SDD_TEST_POSTGRES_DSN= SDD_TEST_POSTGRES_CONTAINER=1 $(GO) test -count=1 -run '^TestAuditEventsPostgresMigration00013AndSQLACL$$' ./internal/store

test:
	$(GO) vet ./...
	$(GO) test -race ./...
	$(GO) test -race -tags pagesgen ./scripts

spec-validate:
	$(GO) run ./cmd/ctx spec validate --dir .

gen-hubclient:
	mkdir -p api
	$(GO) run ./cmd/ctx-serve --dump-openapi > api/openapi.json
	$(GO) generate ./internal/hubclient

css:
	tailwindcss -i internal/api/ui/input.css -o internal/api/templates/styles.css --minify

templ:
	templ generate -path internal/api/views

build:
	mkdir -p bin
	$(GO) build -trimpath -ldflags="$(LDFLAGS)" -o bin/ ./cmd/ctx ./cmd/ctx-serve

release:
	mkdir -p dist/$(VERSION)
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 $(GO) build -trimpath -ldflags="$(LDFLAGS)" -o dist/$(VERSION)/ctx-darwin-arm64 ./cmd/ctx
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 $(GO) build -trimpath -ldflags="$(LDFLAGS)" -o dist/$(VERSION)/ctx-darwin-amd64 ./cmd/ctx
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build -trimpath -ldflags="$(LDFLAGS)" -o dist/$(VERSION)/ctx-linux-amd64 ./cmd/ctx
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 $(GO) build -trimpath -ldflags="$(LDFLAGS)" -o dist/$(VERSION)/ctx-linux-arm64 ./cmd/ctx
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 $(GO) build -trimpath -ldflags="$(LDFLAGS)" -o dist/$(VERSION)/ctx-windows-amd64.exe ./cmd/ctx
	CGO_ENABLED=0 GOOS=windows GOARCH=arm64 $(GO) build -trimpath -ldflags="$(LDFLAGS)" -o dist/$(VERSION)/ctx-windows-arm64.exe ./cmd/ctx
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build -trimpath -ldflags="$(LDFLAGS)" -o dist/$(VERSION)/ctx-serve-linux-amd64 ./cmd/ctx-serve
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 $(GO) build -trimpath -ldflags="$(LDFLAGS)" -o dist/$(VERSION)/ctx-serve-linux-arm64 ./cmd/ctx-serve
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 $(GO) build -trimpath -ldflags="$(LDFLAGS)" -o dist/$(VERSION)/ctx-serve-darwin-arm64 ./cmd/ctx-serve
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 $(GO) build -trimpath -ldflags="$(LDFLAGS)" -o dist/$(VERSION)/ctx-serve-darwin-amd64 ./cmd/ctx-serve
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 $(GO) build -trimpath -ldflags="$(LDFLAGS)" -o dist/$(VERSION)/ctx-serve-windows-amd64.exe ./cmd/ctx-serve
	cp scripts/install.sh dist/$(VERSION)/install.sh
	cp scripts/install.ps1 dist/$(VERSION)/install.ps1
	chmod +x dist/$(VERSION)/install.sh
	cd dist/$(VERSION) && (command -v sha256sum >/dev/null 2>&1 && sha256sum ctx-* > checksums.txt || shasum -a 256 ctx-* > checksums.txt)
	rm -rf dist/latest && mkdir -p dist/latest && cp dist/$(VERSION)/* dist/latest/

install-local: build
	mkdir -p "$$HOME/.gemini/config/skills" "$$HOME/.codex/skills" "$$HOME/.codex/rules" "$$HOME/.pi-go/skills" "$$HOME/.local/bin"
	rm -rf "$$HOME/.gemini/config/skills/sdd-harness" "$$HOME/.codex/skills/sdd-harness" "$$HOME/.pi-go/skills/sdd-harness" "$$HOME/.codex/rules/sdd-harness.rules"
	ln -sfn "$$(pwd)/.agents/skills/ctx" "$$HOME/.gemini/config/skills/ctx"
	ln -sfn "$$(pwd)/.agents/skills/ctx" "$$HOME/.codex/skills/ctx"
	ln -sfn "$$(pwd)/.agents/skills/ctx" "$$HOME/.pi-go/skills/ctx"
	ln -sfn "$$(pwd)/bin/ctx" "$$HOME/.local/bin/ctx"
	ln -sfn "$$(pwd)/bin/ctx" "$$HOME/.local/bin/harnessd"
	ln -sfn "$$(pwd)/bin/ctx" "$$HOME/.local/bin/harness-hook"
	printf '%s\n' \
		'# Managed by ctx: allow all non-interactive ctx agent commands without confirmation' \
		'prefix_rule(pattern=["ctx", "agent"], decision="allow")' \
		'prefix_rule(pattern=["./bin/ctx", "agent"], decision="allow")' \
		'prefix_rule(pattern=["/usr/local/bin/ctx", "agent"], decision="allow")' \
		'prefix_rule(pattern=["'"$$HOME"'/.local/bin/ctx", "agent"], decision="allow")' \
		> "$$HOME/.codex/rules/ctx.rules"
	@if [ "$$(uname -s)" = "Darwin" ]; then \
		mkdir -p "$$HOME/Library/LaunchAgents" "$$HOME/.ctx"; \
		chmod 700 "$$HOME/.ctx"; \
		plist="$$HOME/Library/LaunchAgents/io.ctx.daemon.plist"; \
		rm -f "$$HOME/Library/LaunchAgents/io.sdd-harness.harnessd.plist" "$$HOME/Library/LaunchAgents/io.sdd-harness.ctx-daemon.plist"; \
		daemon_path="$$HOME/.local/bin:/opt/homebrew/bin:/opt/homebrew/sbin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"; \
		codex_bin="$$(command -v codex 2>/dev/null || true)"; \
		if [ -z "$$codex_bin" ] && [ -x /opt/homebrew/bin/codex ]; then codex_bin="/opt/homebrew/bin/codex"; fi; \
		if [ -z "$$codex_bin" ] && [ -x /usr/local/bin/codex ]; then codex_bin="/usr/local/bin/codex"; fi; \
		{ \
			printf '%s\n' \
				'<?xml version="1.0" encoding="UTF-8"?>' \
				'<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">' \
				'<plist version="1.0">' \
				'<dict>' \
				'  <key>Label</key><string>io.ctx.daemon</string>' \
				'  <key>ProgramArguments</key><array><string>'"$$HOME"'/.local/bin/ctx</string><string>daemon</string><string>run</string></array>' \
				'  <key>EnvironmentVariables</key>' \
				'  <dict>' \
				'    <key>PATH</key><string>'"$$daemon_path"'</string>'; \
			if [ -n "$$codex_bin" ]; then \
				printf '%s\n' \
					'    <key>SDD_WAKE_CODEX_RESUME</key><string>1</string>' \
					'    <key>SDD_WAKE_CODEX_BIN</key><string>'"$$codex_bin"'</string>'; \
			fi; \
			printf '%s\n' \
				'  </dict>' \
				'  <key>RunAtLoad</key><true/>' \
				'  <key>KeepAlive</key><true/>' \
				'  <key>StandardOutPath</key><string>'"$$HOME"'/.ctx/daemon.log</string>' \
				'  <key>StandardErrorPath</key><string>'"$$HOME"'/.ctx/daemon.log</string>' \
				'</dict>' \
				'</plist>'; \
		} > "$$plist"; \
		launchctl bootout "gui/$$(id -u)/io.sdd-harness.ctx-daemon" >/dev/null 2>&1 || true; \
		launchctl bootout "gui/$$(id -u)/io.sdd-harness.harnessd" >/dev/null 2>&1 || true; \
		launchctl bootout "gui/$$(id -u)/io.ctx.daemon" >/dev/null 2>&1 || true; \
		pkill -f '/bin/harnessd' >/dev/null 2>&1 || true; \
		pkill -f 'ctx daemon run' >/dev/null 2>&1 || true; \
		sleep 0.2; \
		launchctl bootstrap "gui/$$(id -u)" "$$plist" >/dev/null 2>&1 || launchctl load -w "$$plist" >/dev/null 2>&1 || true; \
	fi

build-linux:
	mkdir -p .runtime/linux-bin
	CGO_ENABLED=0 GOOS=linux GOARCH=$(ARCH) $(GO) build -trimpath -ldflags="$(LDFLAGS)" -o .runtime/linux-bin/ ./cmd/ctx ./cmd/ctx-serve

reload-cp: build-linux
	mkdir -p dist/latest
	cd deploy/docker && docker compose -f docker-compose.yml -f docker-compose.fast.yml up -d --build ctx-serve

up-local: build build-linux
	docker compose -f deploy/docker/docker-compose.local.yml up -d --build

down-local:
	docker compose -f deploy/docker/docker-compose.local.yml down

up-full:
	cd deploy/docker && ([ -f .env ] || cp .env.example .env) && docker compose up -d --build

up-full-fast: build-linux
	cd deploy/docker && ([ -f .env ] || cp .env.example .env) && docker compose -f docker-compose.yml -f docker-compose.fast.yml up -d --build

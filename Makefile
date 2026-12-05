GO ?= go
ARCH ?= $(shell uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')

.DEFAULT_GOAL := tui
.PHONY: check test test-postgres build build-linux install-local reload-cp up-local down-local up-full up-full-fast spec-validate tui tui-open opentui-install opentui-test web-install web-build web-stage-fast web-test web-dev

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

check: test spec-validate opentui-test web-test

test-postgres:
	@test -n "$$SDD_TEST_POSTGRES_DSN" || (echo 'SDD_TEST_POSTGRES_DSN должен указывать на одноразовую базу данных PostgreSQL' >&2; exit 1)
	$(GO) test -count=1 -run '^Test(TaskCollaboration|TasksAndWebSessions)Postgres$$' ./internal/store

tui: build
	CONTROL_PLANE_URL=$${CONTROL_PLANE_URL:-http://127.0.0.1:8799} \
	CONTROL_PLANE_TOKEN=$${CONTROL_PLANE_TOKEN:-sdd-admin-change-me} \
	./bin/ctx tui --repo .

opentui-install:
	cd ui/opentui && bun install --frozen-lockfile

opentui-test: opentui-install
	cd ui/opentui && bun run typecheck && bun test

web-install:
	cd ui/web && bun install --frozen-lockfile

web-build: web-install
	cd ui/web && bun run build

web-stage-fast: web-build
	mkdir -p .runtime/linux-bin
	rm -rf .runtime/linux-bin/web
	cp -R ui/web/dist .runtime/linux-bin/web

web-test: web-install
	cd ui/web && bun run typecheck && bun test

web-dev: web-install
	cd ui/web && VITE_API_TARGET=$${CONTROL_PLANE_URL:-http://127.0.0.1:8799} bun run dev

tui-open: build opentui-install
	./bin/ctx tui --opentui --repo .

test:
	$(GO) vet ./...
	$(GO) test -race ./...

spec-validate:
	$(GO) run ./cmd/ctx spec validate --dir .

build:
	mkdir -p bin
	$(GO) build -trimpath -ldflags="-s -w" -o bin/ ./cmd/...

install-local: build
	mkdir -p "$$HOME/.gemini/config/skills" "$$HOME/.codex/skills" "$$HOME/.codex/rules" "$$HOME/.pi-go/skills" "$$HOME/.local/bin"
	chmod +x "$$(pwd)/scripts/launch-harnessd-local.sh"
	ln -sfn "$$(pwd)/.agents/skills/sdd-harness" "$$HOME/.gemini/config/skills/sdd-harness"
	ln -sfn "$$(pwd)/.agents/skills/sdd-harness" "$$HOME/.codex/skills/sdd-harness"
	ln -sfn "$$(pwd)/.agents/skills/sdd-harness" "$$HOME/.pi-go/skills/sdd-harness"
	ln -sfn "$$(pwd)/bin/ctx" "$$HOME/.local/bin/ctx"
	ln -sfn "$$(pwd)/bin/harnessd" "$$HOME/.local/bin/harnessd"
	ln -sfn "$$(pwd)/bin/harness-hook" "$$HOME/.local/bin/harness-hook"
	ln -sfn "$$(pwd)/scripts/launch-harnessd-local.sh" "$$HOME/.local/bin/sdd-harnessd-launch"
	printf '%s\n' \
		'# Managed by sdd-harness: allow all non-interactive ctx agent commands without confirmation' \
		'prefix_rule(pattern=["ctx", "agent"], decision="allow")' \
		'prefix_rule(pattern=["./bin/ctx", "agent"], decision="allow")' \
		'prefix_rule(pattern=["/usr/local/bin/ctx", "agent"], decision="allow")' \
		'prefix_rule(pattern=["'"$$HOME"'/.local/bin/ctx", "agent"], decision="allow")' \
		> "$$HOME/.codex/rules/sdd-harness.rules"
	@if [ "$$(uname -s)" = "Darwin" ]; then \
		mkdir -p "$$HOME/Library/LaunchAgents"; \
		plist="$$HOME/Library/LaunchAgents/io.sdd-harness.harnessd.plist"; \
		printf '%s\n' \
			'<?xml version="1.0" encoding="UTF-8"?>' \
			'<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">' \
			'<plist version="1.0">' \
			'<dict>' \
			'  <key>Label</key><string>io.sdd-harness.harnessd</string>' \
			'  <key>ProgramArguments</key><array><string>'"$$HOME"'/.local/bin/sdd-harnessd-launch</string></array>' \
			'  <key>RunAtLoad</key><true/>' \
			'  <key>KeepAlive</key><true/>' \
			'  <key>StandardOutPath</key><string>/tmp/sdd-harnessd.log</string>' \
			'  <key>StandardErrorPath</key><string>/tmp/sdd-harnessd.log</string>' \
			'</dict>' \
			'</plist>' > "$$plist"; \
		launchctl bootout "gui/$$(id -u)/io.sdd-harness.harnessd" >/dev/null 2>&1 || true; \
		pkill -f '/bin/harnessd' >/dev/null 2>&1 || true; \
		sleep 0.2; \
		launchctl bootstrap "gui/$$(id -u)" "$$plist" >/dev/null 2>&1 || launchctl load -w "$$plist" >/dev/null 2>&1 || true; \
	fi

build-linux:
	mkdir -p .runtime/linux-bin
	CGO_ENABLED=0 GOOS=linux GOARCH=$(ARCH) $(GO) build -trimpath -ldflags="-s -w" -o .runtime/linux-bin/ ./cmd/...

reload-cp: build-linux web-stage-fast
	cd deploy/docker && docker compose -f docker-compose.yml -f docker-compose.fast.yml up -d --build control-plane

up-local: build build-linux web-stage-fast
	docker compose -f deploy/docker/docker-compose.local.yml up -d --build

down-local:
	docker compose -f deploy/docker/docker-compose.local.yml down

up-full:
	cd deploy/docker && ([ -f .env ] || cp .env.example .env) && docker compose up -d --build

up-full-fast: build-linux web-stage-fast
	cd deploy/docker && ([ -f .env ] || cp .env.example .env) && docker compose -f docker-compose.yml -f docker-compose.fast.yml up -d --build

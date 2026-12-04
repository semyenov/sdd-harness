# sdd-harness

Team context platform and remote hook-enforced Spec-Driven Development (SDD) harness written in Go.

## Scope

The project focuses strictly on two pillars:

1. **Shared Team Context (`control-plane` + OpenViking):**
   - Deterministic Git and Confluence Data Center synchronization via River jobs on PostgreSQL 17.
   - Hierarchical context storage (`viking://`) with L0/L1/L2 progressive loading via OpenViking.
   - Explicit governance boundary: agents propose notes/decisions; humans approve exact SHA-256 versions before publication to shared team context.
   - OpenAPI 3.1 REST API (Huma v2), persistent SSE stream (`LISTEN/NOTIFY`), and Streamable HTTP MCP (`/mcp`).
2. **Remote SDD Harness (`harnessd` + `harness-hook`):**
   - Runs inside a Docker container (portable to any remote Linux VM) alongside `pi-go` (primary pure-Go runtime), `codex`, and `agy`.
   - Enforces SDD phases (`spec`, `implement`, `review`), `git worktree` isolation, `cel-go` policy gates, secret/PII redaction, SHA-256 file write evidence, and deterministic `Stop` verification (`checks.json` + circuit breaker + `admission.json`).
   - Routes model traffic and OpenViking indexing calls through a unified Go LLM proxy (`maximhq/bifrost`).

## Spec-Driven Workflow (OpenSpec)

All changes start in `openspec/`:

- `openspec/config.yaml` -- project OpenSpec configuration and rules.
- `openspec/specs/` -- living baseline capability specifications (populated when changes are archived).
- `openspec/changes/` -- active change proposals (`proposal.md`, `design.md`, `tasks.md`, and delta `specs/`).

Browse `openspec/changes/` for current proposals and `openspec/changes/archive/` for archived changes.

## Local quickstart

Install Go 1.26.10 or newer, Make, and Docker with the Compose plugin. From the repository root:

```sh
make up-local
CONTROL_PLANE_TOKEN=sdd-admin-dev-token make tui
# When finished:
make down-local
```

`up-local` builds host and Linux binaries, then starts PostgreSQL and the control plane. The local Compose stack listens on `127.0.0.1:8799` (control plane) and `127.0.0.1:5439` (PostgreSQL); its default bootstrap admin token is `sdd-admin-dev-token`. These credentials are for local development only. The local stack does not start OpenViking; configure `OPENVIKING_URL` to use an existing instance. `down-local` stops the services but retains the PostgreSQL volume. For the Bun-based task workspace, see OpenTUI below.

### Optional agent startup

From the repository root, run `make agent` to print the recommended next step and local Compose service status **before the first agent prompt**, then launch `agy --dangerously-skip-permissions`. This automatically approves all tool permission requests; run `agy` directly to keep permission prompts. To choose another trusted local executable, use `SDD_AGENT=codex make agent` (one executable name or path, not a shell command). Use `make agent-status` for the same report without launching an agent.

The report uses the existing `./bin/ctx next --dir .` without `--run` and queries the local stack with `docker compose ps --all`. It makes no model call, starts no services, and does not install or rebuild anything. Missing status sources do not prevent agent launch. If `bin/ctx` is missing, build it explicitly when ready. Launching the agent directly bypasses this terminal report: the repository workflow in `.agents/skills/sdd-harness/SKILL.md` guides the agent’s **first response** after user input, not output before the prompt.

## Development checks

Use Go 1.26.10 or newer (as specified in `go.mod`), a C compiler for the race detector, and Bun for the OpenTUI checks. `make check` runs Go vet and race tests, OpenSpec validation, and OpenTUI typechecking and tests (including a frozen Bun dependency install). Run these individually with `make test`, `make spec-validate`, or `make opentui-test`. Set `GO` to override the Go executable; set `ARCH` to override the target architecture for `make build-linux`.

### PostgreSQL integration test

`make test` skips the PostgreSQL integration test unless `SDD_TEST_POSTGRES_DSN` is set. To run it explicitly, provide a **disposable** PostgreSQL database: the test runs migrations and writes data without cleaning it up. For example, with Docker:

```sh
docker run --rm -d --name sdd-test-postgres -e POSTGRES_PASSWORD=test -e POSTGRES_DB=sdd_test -p 127.0.0.1:55432:5432 postgres:17
# Wait until ready:
until docker exec sdd-test-postgres pg_isready -U postgres -d sdd_test; do sleep 1; done
SDD_TEST_POSTGRES_DSN='postgres://postgres:test@127.0.0.1:55432/sdd_test?sslmode=disable' make test-postgres
docker stop sdd-test-postgres
```

`make test-postgres` fails if the DSN is missing and disables test caching. Stop the container even if the test fails.

## Default Go Task Workbench (`ctx tui`)

`ctx tui` launches the rebuilt Go task workbench (`internal/tui/workbench`) without requiring Bun. It owns task navigation, OpenSpec inspection, checklist updates, Git diff/commit/merge preview, checks, Team governance, and System diagnostics, and hands off interactive agent work to an explicitly selected local client (`codex`, `agy`, or `pigo` when verified callbacks are supported).

- **Home & Task detail:** `Up`/`Down` previews tasks; `Enter` opens task detail (`Spec -> Approve -> Implement -> Verify -> Review -> Archive`). `Esc` returns to the originating screen and focus. `Ctrl+K` opens contextual commands; `F9` toggles native terminal text selection.
- **Verified local client handoff:** Before launching a local client, the chooser checks canonical worktree membership, explicit `.context/session.json` task/change binding (never authorizing discovery-only fallbacks), fresh `.context/brief.md`, installed executable, and verified required callbacks. On exit or failure, terminal control returns to the workbench and only the originating task refreshes without auto-retrying.
- **Migration & rollback:** Existing `.context/session.json` conversation references (owned and ownerless) remain untouched without conversion or automatic resume. If rollback to the prior embedded-chat migration binary (`Export chat`) is required, redeploy the verified prior migration binary without modifying task data or falling back to OpenTUI. The optional OpenTUI preview (`ctx tui --opentui`) retains its own chat and bridge behavior.

## OpenTUI Task Workspace

From the checkout, run `make tui-open` to build `ctx`, install the pinned Bun dependencies, and open the task workspace. After the first build, launch it with `./bin/ctx tui --opentui --repo .` or pass the path to another configured repository. The command uses the existing `ctx` user configuration and workspace registry. Agent turns require a configured Codex, Antigravity, or harness-patched Pi Go executable.

- `Ctrl+P` opens commands, `Ctrl+O` switches tasks, and `Ctrl+X` then `N` creates a task.
- Type `/` in the composer for commands such as `/spec`, `/checklist`, `/diff`, `/checks`, `/verify`, and `/home`.
- `Tab` cycles agents when typing, `Enter` sends a message, `Alt+Enter` inserts a newline, and `Esc` cancels an active operation.
- The footer shows the next task action. Click it or press `Ctrl+R` to follow it. After a failed check it opens the failing output. On a completed task it opens the verification results.
- `Ctrl+X` then `B` toggles the context sidebar. `F2`, `F3`, `F4`, and `F5` open Documents, Changes, Checks, and Checklist. In Documents, `/` filters by file path and `Esc` backs out one level. `Ctrl+T` runs the selected step from either the Checks list or its output pane. The pane updates when the run reports its result.
- `Ctrl+Tab` and `Ctrl+Shift+Tab` move between open task tabs. `Ctrl+X` then `W` closes the active tab and `/reopen` restores it. Click a tool row or use `/tools` to expand its details.
- `Ctrl+L` refreshes the workspace. `Ctrl+C` exits.

Use `make opentui-test` for the terminal component tests. The default `ctx tui` is the Go client with Team and System views.

### Задача и команда

Запустите `make tui-open`. На экране задачи видны её цель, этап и следующее действие. Через `F6` можно перейти в общую базу и вернуться к черновику. В задаче команда `/materials` открывает закрепления и автоматическую подборку.

В разделе «Команда» введите поисковый запрос и нажмите Enter. Откройте результат, выберите задачу через Ctrl+O и закрепите просмотренную редакцию через Ctrl+S. Для коллег включите файл `.task-id` из каталога изменения в Git. При обновлении источника Ctrl+U открывает сравнение версий. Закреплённые материалы для агента сохраняются в `.context/tasks/<uuid>/pins.json`.

Ctrl+N открывает черновик предложения, F2 выбирает тип, Tab меняет поле, Ctrl+S отправляет. Ревьюер открывает «На согласовании» через Tab. Стрелки вправо и влево меняют фильтр. Ctrl+A или Ctrl+R открывает решение по просмотренной редакции; Ctrl+S подтверждает его. Если публикация прервана, администратор может повторить её из фильтра «Публикация». Для общей базы нужен настроенный control-plane с миграциями 00002 и 00003.

### Окна чтения

F7 открывает снимок текущего содержимого в отдельном окне внутри TUI. Так можно читать документ, diff, результат проверки, переписку или материал команды. Esc возвращает к исходному экрану, F8 снова показывает окна. Tab и Shift+Tab переключают их. От 100 колонок F2 ставит рядом два окна; при сужении терминала остаётся видно выбранное. В каждом окне свой поиск по строкам: / вводит запрос, Enter завершает ввод, n и Shift+N перемещают между найденными строками. Ctrl+W закрывает текущее окно. Снимки хранятся до выхода из TUI.

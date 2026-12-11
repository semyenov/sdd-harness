# Справочник команд CTX (`ctx agent` vs `ctx`) и диагностика

Бинарник: `./bin/ctx` в репозитории, иначе `ctx` из `PATH`. Агент использует только `ctx agent ...` (без `curl`, MCP и TTY/governance команд). Подробные флаги любой команды: `ctx agent <cmd> --help`.

> **Памятка по Markdown и shell:** любой многострочный Markdown в CLI передавайте через `--body-file` или одинарные кавычки `'...'` / heredoc `<<'EOF'` (**никогда** не используйте бэктики внутри двойных кавычек `"..."` в shell!). Внутри `--option id:label:desc:style` **не ставьте запятые**.

## Контекст и диагностика (read-only)

- `ctx agent brief [--dir .]` -- worktree, ветка, `behind_main`, фаза, спек/дрейф, задачи, `discovery_state`, шаг навыка, здоровье `CTX Hub`/OpenViking. По умолчанию используйте текстовый вывод (без `--json`, чтобы не раздувать контекст на больших репозиториях).
- `ctx agent discover [--dir .] [--json]` -- детерминированное read-only сканирование brownfield-репозитория (многоязычный `gotreesitter`: Go, Java, TS, Python, Kotlin, Rust; стек, точки входа, модули, БД/миграции, тесты, CI, интеграции) без LLM и секретов.
- `ctx agent pack "<запрос>" [--repo <name>] [--spec <slug>] [--limit 6] [--full]` (также `ctx pack "<запрос>" --repo <name>` для мультирепозиторных хабов) -- гибридный пакет контекста (PostgreSQL + решения + OpenViking). **JIT-правило:** сначала вызывайте без `--full` (`--limit 6`), затем `--full` или `ctx agent spec get <slug>` точечно для 1-2 нужных артефактов. Приоритет доверия: `AGENTS.md` + `openspec/specs/` + `approved` proposals > `ctx agent search`.
- `ctx agent search "<запрос>" [--zone confirmed|team] [--limit 10]` -- поиск по базе знаний.
- `ctx agent spec list` / `ctx agent spec get <slug>` -- спецификации `CTX Hub`.
- `ctx agent spec audit [--dir .] [--strict] [--json]` -- аудит каноничности каталогов в `openspec/specs/`.
- `ctx agent proposal list [--status approved|pending|rejected|all]` -- решения и предложения команды.
- `ctx agent proposal wait <id>` -- SSE-ожидание решения человека по предложению.
- `ctx agent maintainers list` / `ctx agent maintainers resolve --capability <cap> [--task <id>]` -- read-only просмотр и маршрутизация мейнтейнеров возможностей.
- `ctx agent wave plan [--dir .]` / `ctx agent wave status [--dir .]` -- read-only DAG активных волн OpenSpec, пересечения `owned_paths`, прогресс worktree и конфликты `merge-tree`.
- `ctx agent ov status [--tasks]` / `ctx agent ov consistency` / `ctx agent ov skills` -- read-only диагностика OpenViking (наблюдатель, консистентность ФС/индекса `viking://resources`, скиллы).
- `ctx agent audit [status]` / `ctx agent audit explain "<причина>"` -- диагностика маркеров аудита `CTX Daemon` и черновик пояснения для человека перед `ctx unlock`.

## Жизненный цикл и проверки

- `ctx agent start <slug> --why "..." [--ticket <KEY>] [--project <proj>] [--wave <N>] [--owned-path <path>...] [--depends-on <slug>...] [--base-ref <ref>] [--no-log]` -- создать worktree `.worktrees/feat-<slug>` (`phase=spec`) и каркас OpenSpec. **Флаг `--why "..."` обязателен** (1-2 предложения). Для параллельных задач указывайте `--owned-path` и `--depends-on`.
- `ctx agent spec validate --dir <wt> [--change <slug>]` -- валидация OpenSpec.
- `ctx agent spec repin [<slug>] --dir <wt>` -- переприкрепить SHA-256 после согласованной правки спека.
- `ctx agent spec archive <slug> --dir <wt>` -- проверка и архивация изменения OpenSpec.
- `ctx agent phase <spec|implement|review> --dir <wt> [--spec <slug>]` -- переключить фазу.
- `ctx agent task list [--dir <wt>]` / `ctx agent task done <N> [--dir <wt>]` (алиас `checklist`) -- чек-лист `tasks.md`.
- `ctx agent check --dir <wt> [--json]` -- проверки `.ctx/checks.json` (L0-сводка fail-open, `--no-log` отключает).
- `ctx agent arch init [--dir <wt>] [--force]` / `ctx agent arch check --dir <wt>` -- генерация и проверка C4-манифеста `openspec/architecture.yaml` и C3-границ пакетов (включая `stdlib_only`).
- `ctx agent diff [--dir <wt>] [--base <ref>]` -- read-only diff и `# Review snapshot: <sha>`.
- `ctx agent log "<текст>" [--dir <wt>]` (алиас `note`) -- короткая содержательная L0-заметка в тред задачи (что сделано, какие тесты пройдены, риски; без сырых логов/секретов).
- `ctx agent propose "<заголовок>" --kind <note|decision|spec_delta> --body "..." [--dir <wt>]` (также `ctx agent proposal create`) -- проактивное предложение в `/proposals` для улучшений вне текущего скоупа (не дублируйте запросы пользователя из чата; передавайте `--body` inline или через `--body-file`).
- `ctx agent checkpoint create --stage <plan|review> --dir <wt> --change <slug>` -- публикация полного пакета OpenSpec в `/pages/{id}` для `CHECKPOINT 1`/`2`.
- `ctx agent page create --task-id <uuid> --option id:label:desc:style [--body-file <path>]` -- создание интерактивной страницы `/pages/{id}` (без запятых внутри `--option`).
- `ctx agent page wait --id <uuid> [--timeout 2h]` -- SSE-ожидание решения человека на странице `/pages/{id}`.
- `ctx agent page get|list|close` -- управление страницами `/pages/{id}`. При ответе в чате или новой редакции закрывайте старую (`ctx agent page close --id <uuid> --reason "..."`).
- `ctx agent close --task <id> --change <slug>` -- закрытие задачи (`status=done`) с механическим отчетом по git-коммиту после индивидуального `CHECKPOINT 2`.
- `ctx agent finish <slug> --dir <wt> [--commit "<msg>"] [--path ...] [--merge] [--cleanup]` -- финализация (drift -> архив -> валидация -> коммит -> 3-way merge -> sync -> cleanup).
- `ctx agent merge-sync --dir <wt> [--base <ref>] [--continue] [--abort]` -- подтянуть `base_branch` (`main`/`develop`) в worktree (3-way автослияние OpenSpec).
- `ctx agent sync [--dir <wt>]` -- синхронизация `CTX Hub`/OpenViking и `.ctx/`.

## Командная работа, аренда и передачи

- `ctx agent team-task` -- командные задачи проекта (подробный маршрут: `./team-task-chat.md`).
- `ctx agent lease register --task <id> --parent-key <key> [--role "<role>"]` / `ctx agent lease list|takeover|release` -- регистрация воркера/субагента и управление владением worktree.
- `ctx agent handoff create --summary "..." [--task <uuid>] [--to <actor> | --capability <cap>] [--worktree <key> --transfer-lease] [--ref <path>...]` -- формальная передача задачи другому участнику или мейнтейнеру.
- `ctx agent handoff list|accept|complete|decline` -- просмотр и жизненный цикл передач задач.
- `ctx agent mail send --task-id <id> --kind consult --to-worktree <branch-or-key> [--to-session <sid>] --body "..."`
- `ctx agent mail reply --task-id <id> --parent <msg-id> --to-session <sid> --body "..."`
- `ctx agent mail list --task-id <id>` / `ctx agent mail inbox` / `ctx agent mail subscribe|unsubscribe --task-id <id>`
- Anti-ping-pong: лимит `4` последовательных хода агентов -> `409 Conflict` (сбрасывается человеком/системой).

## Команды только для человека-оператора (заблокированы в `PolicyEngine`)

- **Инициализация и диагностика:** `ctx init`, `ctx doctor --brownfield`.
- **Мультирепозиторий и волны:** `ctx repo add|list|sync [--dry-run]`, `ctx wave up|merge`.
- **OpenViking и мейнтейнеры:** `ctx ov reindex`, `ctx ov skills update|delete`, `ctx maintainers set|remove`.
- **Архитектура и бэкапы:** `ctx arch export --format structurizr|mermaid`, `ctx backup create|list|verify|restore|prune`.
- **Governance:** `ctx approve`, `ctx reject`, `ctx unlock`, `ctx spec approve`, `ctx proposal approve|reject`, `ctx audit reconcile`.
- **TTY и прочее:** `ctx go`, `ctx chat`, `ctx start ... --open`, `ctx notify test`, `ctx apply`.

## Безопасность и восстановление после сбоев

- Не выводите токены, `.env`, `.ctx/session.json`, секреты и промпты; не коммитьте `.ctx/`, `.context/`, `.agents/hooks.json`, `.agents/mcp_config.json`, `.codex/`, `.pi-go/`; без `git add -A` / `git add .`.
- `CTX Daemon unavailable (fail-closed)` -> `pgrep -fl "ctx daemon|harnessd"` или `launchctl print "gui/$(id -u)/io.ctx.daemon"` (`make install-local` на macOS).
- `LOCAL SPEC CHANGED` -> `ctx agent spec validate` -> подтверждение человека -> `ctx agent spec repin <slug> --dir <wt>`.
- `unresolved pre-action audit marker` -> `ctx agent audit`, `git status`, `ctx agent audit explain "<причина>"`, затем человек выполняет `ctx unlock`.
- Деградация поиска / рассинхрон OpenViking -> `ctx agent ov status` и `ctx agent ov consistency` (переиндексацию `ctx ov reindex` выполняет только оператор).
- Неканонические каталоги в `openspec/specs/` -> `ctx agent spec audit --dir <wt> --strict`.

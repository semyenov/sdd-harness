# Справочник команд CTX (`ctx agent` vs `ctx`) и диагностика

Бинарник: `./bin/ctx` в репозитории, иначе `ctx` из `PATH`. Агент использует только `ctx agent ...` (без `curl`, MCP и TTY/governance команд). Подробные флаги любой команды: `ctx agent <cmd> --help`.

> **Памятка по Markdown, shell и алиасам:**
> - Многострочный Markdown передавайте через `--body-file` или одинарные кавычки `'...'` / heredoc `<<'EOF'` (**никогда** не используйте бэктики внутри `"..."` в shell). Внутри `--option id:label:desc:style` **не ставьте запятые**.
> - Флаги `--task` и `--task-id` взаимозаменяемы во всех агентских командах (`page create`, `mail`, `close`, `lease register`, `handoff`, `maintainers resolve`).

## Контекст и диагностика (read-only)

- `ctx agent brief [--dir .] [--full] [--json]` -- быстрый компактный брифинг по умолчанию (топ-5 worktrees, 1-строчная сводка волн, агентские подсказки `ctx agent ...`). Используйте `--full` только если нужен полный радар `merge-tree` и все worktrees; избегайте `--json` на больших репозиториях.
- `ctx agent discover [--dir .] [--json]` -- детерминированное read-only сканирование brownfield-репозитория (`gotreesitter`: Go, Java, TS, Python, Kotlin, Rust) без LLM и секретов.
- `ctx agent pack "<запрос>" [--repo <name>] [--spec <slug>] [--limit 6] [--full]` (также `ctx pack "<запрос>" --repo <name>`) -- гибридный пакет контекста (PostgreSQL FTS + OpenViking semantic + RRF; при непустом запросе нерелевантные `team_decision` не подмешиваются). **JIT-правило:** сначала без `--full`, затем `--full` или `spec get` точечно для 1-2 артефактов.
- `ctx agent search "<запрос>" [--zone confirmed|team] [--limit 10]` -- компактный гибридный поиск по базе знаний.
- `ctx agent spec list` / `ctx agent spec get <slug>` -- спецификации `CTX Hub`.
- `ctx agent spec audit [--dir .] [--strict] [--json]` -- аудит каноничности каталогов в `openspec/specs/`.
- `ctx agent proposal list [--status approved|pending|rejected|all]` -- решения и предложения команды.
- `ctx agent proposal wait <id>` -- SSE-ожидание решения человека по предложению.
- `ctx agent maintainers list [--json]` / `ctx agent maintainers resolve --capability <cap> [--task <id>]` -- просмотр (компактный текст по умолчанию, JSON без `$schema` по `--json`) и маршрутизация мейнтейнеров.
- `ctx agent wave plan [--dir .]` / `ctx agent wave status [--dir .]` -- read-only DAG активных волн OpenSpec, пересечения `owned_paths`, прогресс worktree и конфликты `merge-tree`.
- `ctx agent ov status [--tasks]` / `ctx agent ov consistency` / `ctx agent ov skills` -- read-only диагностика OpenViking (наблюдатель, консистентность ФС/индекса `viking://resources`, скиллы).
- `ctx agent audit [status]` / `ctx agent audit explain "<причина>"` -- диагностика маркеров аудита `CTX Daemon` и черновик пояснения для человека перед `ctx unlock`.

## Жизненный цикл и проверки

- `ctx agent start <slug> --why "..." [--capability <cap> | --cap <cap>] [--ticket <KEY>] [--project <proj>] [--wave <N>] [--owned-path <path>...] [--depends-on <slug>...] [--base-ref <ref>] [--no-log]` -- создать worktree `.worktrees/feat-<slug>` (`phase=spec`) и каркас OpenSpec. **Флаг `--why "..."` обязателен.** Всегда передавайте `--capability <cap>` для существующей capability, чтобы не плодить заглушку `specs/ctx-cli-and-home/spec.md` (для новой capability добавьте `new_capability: true` в YAML frontmatter `proposal.md`).
- `ctx agent spec validate --dir <wt> [--change <slug>]` -- строгая валидация OpenSpec.
- `ctx agent spec repin [<slug>] --dir <wt>` -- переприкрепить SHA-256 после согласованной правки спека.
- `ctx agent spec archive <slug> --dir <wt>` -- проверка и архивация изменения OpenSpec.
- `ctx agent phase <spec|implement|review> --dir <wt> [--spec <slug>]` -- переключить фазу worktree (переводите в `review` перед ожиданием `CHECKPOINT 2`).
- `ctx agent task list [--dir <wt>]` / `ctx agent task done <N> [--dir <wt>]` (алиас `checklist`) -- чек-лист `tasks.md`.
- `ctx agent check --dir <wt> [--json]` -- проверки `.ctx/checks.json` (L0-сводка fail-open, `--no-log` отключает).
- `ctx agent arch init [--dir <wt>] [--force]` / `ctx agent arch check --dir <wt>` -- генерация и проверка C4-манифеста `openspec/architecture.yaml` и C3-границ пакетов.
- `ctx agent diff [--dir <wt>] [--base <ref>]` -- read-only diff и `# Review snapshot: <sha>`.
- `ctx agent log "<текст>" [--dir <wt>]` (алиас `note`) -- короткая содержательная L0-заметка в тред задачи `/tasks/{id}` (вехи реализации/ревью, проверки, риски; без сырых логов и секретов).
- `ctx agent propose "<заголовок>" --kind <note|decision|spec_delta> --body "..." [--dir <wt>]` (также `ctx agent proposal create`) -- проактивное предложение в `/proposals` для улучшений вне текущего скоупа (`--body` inline или `--body-file`).
- `ctx agent checkpoint create --stage <plan|review> --dir <wt> --change <slug>` -- публикация полного пакета OpenSpec в `/pages/{id}` для `CHECKPOINT 1`/`2`.
- `ctx agent page create --task <uuid> --option id:label:desc:style [--body-file <path>]` -- создание интерактивной страницы `/pages/{id}`.
- `ctx agent page wait --id <uuid> [--timeout 2h] [--full]` -- SSE-ожидание решения человека (по умолчанию без `body_markdown` для экономии контекста; `--full` включает полный текст).
- `ctx agent page get|list|close` -- управление страницами `/pages/{id}`. Закрывайте устаревшие страницы через `ctx agent page close --id <uuid> --reason "..."`.
- `ctx agent close --task <id> --summary "..." [--change <slug>] [--dir <wt>]` -- закрытие задачи (`status=done`) с механическим отчетом по git-коммиту.
- `ctx agent finish <slug> --dir <wt> [--snapshot <sha>] [--commit "<msg>"] [--path ...] [--merge] [--cleanup]` -- финализация (drift -> архив -> валидация -> коммит -> 3-way merge -> sync -> cleanup).
- `ctx agent merge-sync --dir <wt> [--base <ref>] [--continue] [--abort]` -- подтянуть `base_branch` (`main`/`develop`) в worktree (3-way автослияние OpenSpec).
- `ctx agent sync [--dir <wt>]` -- синхронизация `CTX Hub`/OpenViking и `.ctx/`.

## Командная работа, аренда и передачи

- `ctx agent team-task` -- командные задачи проекта (подробный маршрут: `./team-task-chat.md`).
- `ctx agent lease register --task <id> --parent-key <key> [--role "<role>"]` / `ctx agent lease list|takeover|release` -- регистрация воркера/субагента и управление владением worktree.
- `ctx agent handoff create --summary "..." [--task <uuid>] [--to <actor> | --capability <cap>] [--worktree <key> --transfer-lease] [--ref <path>...]` -- формальная передача задачи другому участнику или мейнтейнеру.
- `ctx agent handoff list|accept|complete|decline` -- просмотр и жизненный цикл передач задач.
- `ctx agent mail send|reply|list|inbox|wait|draft-answer|subscribe|unsubscribe` -- асинхронная почта задач (`--task` / `--task-id`). Anti-ping-pong: лимит `4` последовательных хода агентов -> `409 Conflict`.

## Команды только для человека-оператора (заблокированы в `PolicyEngine`)

- **Инициализация и диагностика:** `ctx init`, `ctx doctor --brownfield`, `ctx daemon status`.
- **Мультирепозиторий и волны:** `ctx repo add|list|sync [--dry-run]`, `ctx wave up|merge`.
- **OpenViking и мейнтейнеры:** `ctx ov reindex`, `ctx ov skills update|delete`, `ctx maintainers set|remove`.
- **Архитектура и бэкапы:** `ctx arch export --format structurizr|mermaid`, `ctx backup create|list|verify|restore|prune`.
- **Governance:** `ctx approve`, `ctx reject`, `ctx unlock`, `ctx spec approve`, `ctx proposal approve|reject`, `ctx audit reconcile`.
- **TTY и прочее:** `ctx go`, `ctx chat`, `ctx start ... --open`, `ctx notify test`, `ctx apply`.

## Failure Modes, `ctx hook` и восстановление

- **Безопасность:** не выводите токены, `.env`, `.ctx/session.json`, секреты и промпты; не коммитьте `.ctx/`, `.context/`, `.agents/hooks.json`, `.agents/mcp_config.json`, `.codex/`, `.pi-go/`; без `git add -A` / `git add .`.
- **Shell в `phase=spec`:** `ctx hook` применяет fail-closed allowlist -- запускайте одиночные read-only команды без `for`, `&&`, `>` (или используйте файловые инструменты `read_file`/`write_file` внутри `<wt>/openspec/`).
- **`[oversight_protected_path]` (запись в `.agents/skills/ctx/`, `credentials.json`, `architecture.yaml`):** не обходите защиту; остановитесь, сложите готовые файлы в `<wt>/openspec/changes/<slug>/bundle/` (или `.patch`) и дайте оператору точную команду применения.
- **`dirty main` при `ctx agent finish --merge`:** никогда не сбрасывайте чужие правки в основном `main`; предложите человеку `git stash push -u && ctx agent finish ... --merge --cleanup && git stash pop` или вариант `[K]` (коммит в ветку без слияния).
- **Stop hook на `CHECKPOINT 2`:** переведите worktree в `phase=review` (`ctx agent phase review --dir <wt>`) до ожидания ответа человека, чтобы Stop hook не перезапускал линтеры впустую.
- **`CTX Daemon unavailable`:** проверьте `ctx daemon status` / `pgrep -fl "ctx daemon|harnessd"` (`make install-local` на macOS; демон защищен single-instance `flock`).
- **`LOCAL SPEC CHANGED`:** `ctx agent spec validate` -> подтверждение человека -> `ctx agent spec repin <slug> --dir <wt>`.
- **`unresolved pre-action audit marker`:** `ctx agent audit` -> `git status` -> `ctx agent audit explain "<причина>"`, затем человек выполняет `ctx unlock`.
- **Деградация OpenViking / неканонические спеки:** `ctx agent ov status`, `ctx agent ov consistency` (переиндексацию `ctx ov reindex` делает оператор), `ctx agent spec audit --dir <wt> --strict`.

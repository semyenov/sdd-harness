# Предложение: Выделенный неймспейс `ctx agent` для ИИ-агентов и эргономика SDD-цикла

## Why

Сейчас пользовательские (интерактивный TUI, запуск чатов, governance-утверждения, ручная сверка аудита) и агентские команды перемешаны в корневом пространстве `ctx`, а на финализации агенту приходится выполнять 5–6 отдельных команд вручную. Кроме того, команды чтения (`search`, `spec list`, `proposal list`) возвращают громоздкий JSON со схемами, `ctx brief` не показывает отставание worktree от `main`, `refreshSessionFromDisk` в `harnessd` не очищает архивный `SpecSlug`, а UI-вызовы `ask_question`/`update_steps` создают лишние crash-маркеры.

Выделение единого подпространства **`ctx agent ...`** четко разделяет поверхность человека-оператора и поверхность ИИ-агента, исключает наличие governance/TTY команд внутри `ctx agent` и делает весь SDD-цикл коротким, надежным и экономным по токенам.

## What Changes

- **Новый подкомандный корень `ctx agent` (`cmd/ctx/main.go`, `cmd/ctx/agent_cmd.go`)** с полным сохранением обратной совместимости всех корневых команд `ctx` для человека и скриптов:
  - `ctx agent brief [--dir .] [--json]` -- единый read-only брифинг (включая `behind_main` для связанных worktree и URL Web UI).
  - `ctx agent start <slug> --why "..."` -- создание worktree и каркаса OpenSpec (без `--open`).
  - `ctx agent phase <spec|implement|review> --dir <wt> [--spec <slug>]` -- переключение фазы SDD.
  - `ctx agent task list [--dir <wt>] [--change <slug>] [--json]` и `ctx agent task done <N> [--dir <wt>] [--change <slug>]` -- просмотр и безопасная отметка чекбоксов `tasks.md`.
  - `ctx agent spec list|get|validate|repin|archive` (без `approve`).
  - `ctx agent pack "<запрос>"`, `ctx agent search "<запрос>"`, `ctx agent proposal list|create` (без `approve`/`reject`), компактный вывод по умолчанию и `--json` по флагу.
  - `ctx agent check [--dir <wt>] [--json]` -- прогон `.harness/checks.json`.
  - `ctx agent diff [--dir <wt>] [--base <ref>]` -- чистый read-only diff для ревью (без `.context/`, `.pi-go/`, `.codex/`, `.agents/hooks.json`, `.agents/mcp_config.json`).
  - `ctx agent finish <slug> --dir <wt> [--merge] [--cleanup] [--no-sync]` -- единая финализация после CHECKPOINT 2 (проверка `LOCAL SPEC CHANGED` -> `archive` -> `validate` -> опционально merge в `main` + `ctx sync` + `worktree sync` -> опционально удаление чистого worktree и ветки).
  - `ctx agent sync [--dir <wt>]` -- синхронизация `control-plane` и локального `.context/`.
  - `ctx agent audit` -- read-only статус маркеров аудита (без `reconcile`).
- **Улучшения `ctxclient` (`internal/ctxclient/`)**:
  - `FinishChange(ctx, client, FinishChangeOptions)` -- единая оркестрация финализации (fail-closed при `LOCAL SPEC CHANGED`, нечистом корне при `--merge` или нечистом worktree при `--cleanup`).
  - `CleanReviewDiff(ctx, worktreeDir, baseRef)` -- чистый diff без служебных каталогов агента.
  - `BriefSummary`: добавление `BehindMain` для связанных worktree и `WebUIURL` (если `control-plane` доступен).
- **Укрепление и багфиксы `harnessd` (`internal/harness/`)**:
  - `PolicyEngine`: блокировать интерактивные TTY-команды `ctx tui`, `ctx go`, `ctx chat`, `ctx start ... --open` для агентов (наряду с уже заблокированными `spec approve`, `proposal approve/reject`, `audit reconcile`).
  - `isOrchestrationTool`: добавить `ask_question`, `update_steps`, `manage_task` (не создают crash-маркеры, продолжают записывать `AuditEvent`).
  - `refreshSessionFromDisk`: корректно сбрасывать `SpecSlug`, `SpecID`, `SpecSHA256`, `PinnedSpecPath`, когда они очищены на диске в `.context/session.json`.
  - `buildGuidanceBlock`: обновить строку интерфейса на `CLI (ctx agent): ...`.
- **Обновление навыка `.agents/skills/sdd-harness/`**:
  - Перевести все 7 файлов навыка на единый префикс `ctx agent ...` (отдельно перечислив пользовательские команды `ctx` в `SKILL.md`).

## Non-Goals

- Удаление или поломка существующих корневых команд `ctx` (`ctx start`, `ctx next`, `ctx spec`, `ctx worktree`, `ctx tui`, `ctx go`, `ctx sync` и т.д.).
- Изменение `cmd/harness-hook` или REST API `control-plane`.

# Возможность: tui-cli

## ADDED Requirements

### Requirement: Выделенный неймспейс команд агента `ctx agent`
CLI `ctx` SHALL предоставлять выделенное подпространство `ctx agent` для всех неинтерактивных операций ИИ-агента (`brief`, `start`, `phase`, `task`, `spec`, `pack`, `search`, `proposal`, `check`, `diff`, `finish`, `sync`, `audit`), физически исключая из него интерактивные TTY-команды (`tui`, `go`, `chat`, `--open`) и операторские команды утверждения/сверки (`spec approve`, `proposal approve/reject`, `audit reconcile`), при сохранении обратной совместимости корневых команд `ctx`. Команды чтения `ctx agent search`, `ctx agent spec list` и `ctx agent proposal list` SHALL возвращать компактный человекочитаемый вывод по умолчанию и полный JSON по флагу `--json`.

#### Scenario: Агент выполняет задачи, diff и компактный поиск через ctx agent
- **GIVEN** worktree с активным изменением OpenSpec, `tasks.md` и доступным `control-plane`
- **WHEN** выполняются `ctx agent brief`, `ctx agent task list`, `ctx agent task done 1`, `ctx agent diff`, `ctx agent search` и `ctx agent proposal list`
- **THEN** задача #1 отмечается `- [x]` в `tasks.md`, `ctx agent diff` исключает `.context/`, а `ctx agent search` и `ctx agent proposal list` возвращают компактный вывод без `"$schema"`

### Requirement: Единая финализация задачи командой `ctx agent finish`
Команда `ctx agent finish <slug> --dir <wt> [--merge] [--cleanup] [--no-sync]` SHALL проверять отсутствие неразрешенного `LOCAL SPEC CHANGED` (отклоняя финализацию до `ctx agent spec repin`), выполнять архивацию и валидацию OpenSpec, а при `--merge` -- безопасно сливать чистую ветку в чистый основной worktree, запускать `POST /api/v1/sources/sync` и обновление `.context/` основного worktree, и при `--cleanup` -- удалять чистый связанный worktree и слитую ветку.

#### Scenario: ctx agent finish блокируется при неразрешенном LOCAL SPEC CHANGED
- **GIVEN** worktree в фазе `implement`, где `openspec/changes/demo/specs/demo/spec.md` изменен относительно `SpecSHA256`
- **WHEN** запускается `ctx agent finish demo --dir <wt>`
- **THEN** команда завершается ошибкой с указанием `ctx agent spec repin`, не выполняя архивацию

#### Scenario: ctx agent finish --merge --cleanup сливает чистую ветку, синхронизирует контекст и убирает worktree
- **GIVEN** связанный worktree на ветке `feat/demo` с закоммиченным изменением, чистый основной worktree на `main` и доступный `control-plane`
- **WHEN** после архивации и коммита запускается `ctx agent finish` (или финализация с `--merge --cleanup`)
- **THEN** ветка сливается в `main`, вызывается `POST /api/v1/sources/sync`, а связанный worktree удаляется

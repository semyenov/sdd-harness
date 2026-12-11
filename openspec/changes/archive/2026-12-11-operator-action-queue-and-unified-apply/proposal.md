---
owned_paths:
  - internal/ctxclient
  - cmd/ctx
  - AGENTS.md
---
# Предложение: operator-action-queue-and-unified-apply

## Why

В повседневной работе с `sdd-harness` ИИ-агенты не могут самостоятельно выполнять операторские действия, защищенные политиками SDD и `tamper-proof oversight` (удаление устаревших worktree, коммит точечных правок спецификаций на `main`, пересборка локальных бинарников и `control-plane`, перенос комплекта `bundle/`, отправка ветки `git push`). В результате агенты выдают в чат многострочные shell-команды, которые человеку приходится вручную копировать и склеивать, что приводит к ошибкам ввода и потере времени. При этом запись одноразовых `.sh`-файлов в отслеживаемые каталоги репозитория загрязняет `git status` и обходит модель контролируемого обзора действий.

## What Changes

- Добавить в `internal/ctxclient` декларативную очередь типизированных операторских действий (`operator_queue.go`), хранящуюся вне отслеживаемого дерева Git (`<git-common-dir>/sdd-operator-queue.json`, права `0600`, атомарная запись через `renameio/v2`, защита от символических ссылок, fail-closed сканирование секретов, строгий allowlist типов без произвольного shell).
- Добавить в пространство агентов `ctx agent ops` (`add`, `list`, `clear`) неинтерактивные команды для постановки, просмотра и очистки ожидающих операторских действий без права их выполнения.
- Расширить операторскую команду `ctx apply` (`cmd/ctx/apply_cmd.go`, `cmd/ctx/apply_ops.go`):
  - дополнить классификаторы `applyLocalPrefixes` и `applyCPPrefixes` недостающими пакетами (`internal/backup/`, `internal/notify/`, `internal/tui/`, `internal/adrparser/`, `internal/ctxpaths/`, `internal/gitops/`, `internal/hubclient/`, `internal/contracts/`);
  - объединить в одном плане `ctx apply` очередь операторских действий, автообнаруженные комплекты `bundle/` и цели пересборки (`install-local`, `reload-cp`);
  - добавить подтверждение `[y/N]` и флаг `--yes` (`-y`) перед выполнением мутирующих действий очереди, детерминированный порядок исполнения (`apply_bundle` -> `prune_worktree` -> `commit_paths` -> `rebuild` -> `git_push`), пошаговую очистку выполненных элементов и поддержку `--dry-run` и `--json`.
- Отображать счетчик ожидающих операторских действий (`PendingOperatorActions`) в `BriefSummary`, `ctx brief` и `ctx status` с прямой подсказкой выполнить `ctx apply`.
- Закрепить в `AGENTS.md` правило передачи операторских действий исключительно через `ctx agent ops add` и единую команду `ctx apply` без многострочных shell-команд и временных `.sh`-файлов в репозитории.

## Boundaries & Constraints

- **Always:** Сохранять обратную совместимость `ctx apply`, `ctx apply --bundle`, `ctx apply --dry-run` и `ctx apply --json`; выполнять git-команды только через нативный `git` с явными срезами аргументов; проверять все аргументы fail-closed как при добавлении в очередь, так и при выполнении; обеспечивать герметичность всех тестов (`t.TempDir()`, `CTX_HOME`/`HOME`).
- **Ask First:** Расширение allowlist типов действий за пределы пяти утвержденных типов (`apply_bundle`, `prune_worktree`, `commit_paths`, `rebuild`, `git_push`) требует отдельного согласования.
- **Never:** Исполнять произвольные shell-строки из очереди, разрешать выполнение очереди из `ctx agent ...`, допускать `git push --force`, записывать секреты в файл очереди или изменять защищенные файлы `.agents/skills/ctx/` напрямую.

## Non-Goals

- Генерация и выполнение произвольных `.sh`-скриптов.
- Изменение политик `CTX Daemon` (`internal/harness/`), серверного API (`cmd/ctx-serve/`) или защищенных файлов `.agents/skills/ctx/`.

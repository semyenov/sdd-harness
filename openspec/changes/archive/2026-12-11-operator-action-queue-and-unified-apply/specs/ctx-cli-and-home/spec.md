# Capability: ctx-cli-and-home

## ADDED Requirements

### Requirement: Декларативная очередь типизированных операторских действий (internal/ctxclient)

Пакет `internal/ctxclient` MUST предоставлять декларативную очередь типизированных операторских действий (`OperatorAction`, `LoadOperatorQueue`, `EnqueueOperatorAction`, `RemoveOperatorAction`, `ClearOperatorQueue`, `ValidateOperatorAction`), хранящуюся в не отслеживаемом Git файле `<git-common-dir>/sdd-operator-queue.json` с правами `0600` и атомарной записью через `github.com/google/renameio/v2`.

Очередь MUST поддерживать исключительно строгий allowlist из пяти типов действий: `apply_bundle`, `prune_worktree`, `commit_paths`, `rebuild` (цели из множества `auto`, `install-local`, `reload-cp`) и `git_push`. Произвольные shell-команды MUST NOT допускаться.

При загрузке, добавлении и повторной валидации перед исполнением очередь MUST работать в режиме fail-closed:
- отклонять символические ссылки по пути файла очереди (`os.Lstat`);
- отклонять любые параметры с ведущим дефисом `-`, символами NUL, path traversal (`..`), абсолютными путями в `commit_paths` и защищенными путями учетных данных (`.env`, `credentials.json`, `.git/`);
- выполнять fail-closed сканирование `Reason` и `CommitMessage` через `internal/security` и отклонять запись при обнаружении секретов;
- дедуплицировать повторное добавление идентичного действия по его каноническому ключу без создания дублей.

#### Scenario: Атомарная постановка, дедупликация и очистка очереди в общем каталоге Git
- **GIVEN** временный git-репозиторий со связанным worktree `.worktrees/feat-demo`
- **WHEN** `EnqueueOperatorAction` вызывается дважды из связанного worktree с тем же действием `rebuild` (`install-local`) и разным `Reason`, а затем вызывается `LoadOperatorQueue` из корня основного репозитория
- **THEN** файл `<git-common-dir>/sdd-operator-queue.json` имеет права `0600`, не отображается в `git status`, содержит ровно одну обновленную запись, а вызов `RemoveOperatorAction` удаляет ее и сохраняет пустую очередь

#### Scenario: Fail-closed отклонение произвольных типов, секретов, симлинков и инъекций аргументов
- **GIVEN** временный git-репозиторий
- **WHEN** предпринимаются попытки добавить действие с неизвестным типом, `Reason`/`CommitMessage` с тестовым секретом, путем `../secret` или `.env` в `commit_paths`, `Branch` начинающимся с `-`, либо прочитать очередь, замененную символической ссылкой
- **THEN** каждая такая операция завершается ошибкой и не модифицирует состояние очереди или целевых файлов

### Requirement: Неинтерактивные команды агента ctx agent ops и видимость очереди в ctx brief / ctx status

Пространство команд `ctx agent` SHALL предоставлять подкоманду `ctx agent ops` (`add`, `list`, `clear`) для постановки, просмотра (включая `--json`) и очистки типизированных операторских действий без возможности их выполнения. Сводка `BriefSummary` (`internal/ctxclient/brief.go`) SHALL включать поле `PendingOperatorActions`, а команды `ctx brief` и `ctx status` SHALL выводить подсказку с количеством ожидающих действий и рекомендацией выполнить `ctx apply`, если очередь не пуста.

#### Scenario: Агент ставит и просматривает действия через ctx agent ops, а ctx status показывает подсказку
- **GIVEN** временный git-репозиторий с чистой очередью
- **WHEN** выполняется `ctx agent ops add rebuild --dir <repo> --target install-local --reason "Пересобрать CLI"`, затем `ctx agent ops list --dir <repo> --json` и `ctx status --dir <repo>`
- **THEN** `ops list --json` возвращает 1 запись с типом `rebuild` и целью `install-local`, `ctx status` выводит уведомление о 1 ожидающем действии оператора и команде `ctx apply`, а `ctx agent ops` не содержит подкоманд исполнения очереди

### Requirement: Единое исполнение очереди, комплектов и пересборки в ctx apply с актуальными префиксами пакетов

Функция `PlanApplyActions` (`cmd/ctx/apply_cmd.go`) MUST дополнительно классифицировать:
- `internal/backup/`, `internal/contracts/`, `internal/ctxpaths/`, `internal/gitops/`, `internal/hubclient/`, `internal/tui/`, `internal/adrparser/` как требующие `install-local`;
- `internal/backup/`, `internal/notify/`, `internal/adrparser/`, `internal/ctxpaths/` как требующие `reload-cp`.

Команда `ctx apply` SHALL поддерживать флаг `--yes` (`-y`) и объединять в едином плане `ApplyPlan` ожидающие элементы очереди (`QueuedActions`), автообнаруженные комплекты `bundle/` (`PendingBundles`) и вычисленные цели пересборки (`install-local`, `reload-cp`):
- при `--dry-run` (и `--dry-run --json`) команда MUST выводить полный объединенный план без мутации репозитория, очереди и маркера `sdd-last-applied-sha`;
- при наличии мутирующих действий очереди (`apply_bundle`, `prune_worktree`, `commit_paths`, `git_push`) без `--yes` в неинтерактивной среде команда MUST завершиться fail-closed ошибкой с подсказкой передать `--yes`, не выполняя ни одного шага;
- при выполнении (`--yes` или подтверждение `[y/N]` в TTY) команда MUST исполнять шаги в детерминированном порядке `apply_bundle` -> `prune_worktree` -> `commit_paths` -> `rebuild` -> `git_push` строго через нативные вызовы `git`/`make` с явными срезами аргументов, проверяя для `prune_worktree`, что путь является связанным worktree (а не корнем репозитория) и не имеет активного `working` lease без `--force`;
- после каждого успешно выполненного шага элемент очереди MUST немедленно удаляться из `sdd-operator-queue.json`, а при сбое одного из шагов уже выполненные элементы не должны оставаться в очереди и повторно выполняться.

#### Scenario: PlanApplyActions учитывает все добавленные пакеты internal/
- **GIVEN** измененные пути `internal/backup/manager.go`, `internal/notify/dispatcher.go`, `internal/tui/inlinehelper/model.go`, `internal/adrparser/parser.go`, `internal/ctxpaths/paths.go`, `internal/gitops/git.go` и `internal/hubclient/client.go`
- **WHEN** для каждого пути вызывается `PlanApplyActions([]string{path}, false)`
- **THEN** `backup`, `adrparser` и `ctxpaths` включают обе цели (`NeedInstallLocal=true` и `NeedReloadCP=true`), `notify` включает `NeedReloadCP=true`, а `tui`, `gitops` и `hubclient` включают `NeedInstallLocal=true`

#### Scenario: Единый ctx apply выполняет commit_paths, prune_worktree и rebuild с пошаговой очисткой очереди
- **GIVEN** временный git-репозиторий с `Makefile` (цель `install-local`), связанным worktree `.worktrees/feat-stale`, измененным файлом `openspec/specs/demo/spec.md` и поставленными через `ctx agent ops add` действиями `prune_worktree`, `commit_paths` и `rebuild`
- **WHEN** сначала выполняется `ctx apply --dir <repo> --dry-run --json`, затем `ctx apply --dir <repo>` без `--yes` в non-TTY, а затем `ctx apply --dir <repo> --yes --json`
- **THEN** `--dry-run --json` показывает все 3 действия без мутаций; запуск без `--yes` в non-TTY отклоняется fail-closed; запуск с `--yes --json` удаляет `.worktrees/feat-stale`, коммитит только `openspec/specs/demo/spec.md`, выполняет `install-local`, обновляет `sdd-last-applied-sha` на новый HEAD и полностью очищает `sdd-operator-queue.json`

#### Scenario: Частичный сбой при исполнении очереди сохраняет прогресс уже выполненных шагов
- **GIVEN** временный git-репозиторий с очередью из `commit_paths` (валидный) и `git_push` (на несуществующий remote `missing-remote`)
- **WHEN** выполняется `ctx apply --dir <repo> --yes`
- **THEN** шаг `commit_paths` успешно коммитится и удаляется из очереди, шаг `git_push` возвращает ошибку и остается единственным невыполненным элементом в `sdd-operator-queue.json`

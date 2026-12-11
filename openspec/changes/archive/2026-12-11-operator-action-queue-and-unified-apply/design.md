# Архитектурный дизайн: operator-action-queue-and-unified-apply

## 1. Общая архитектура

Механизм разделяет постановку задач агентом и исполнение человеком по строгой границе ответственности:

1. **Хранилище очереди (`internal/ctxclient/operator_queue.go`):**
   - Путь файла вычисляется через `git rev-parse --git-common-dir`: `<git-common-dir>/sdd-operator-queue.json`.
   - Расположение в общем каталоге Git гарантирует два свойства: файл никогда не отслеживается Git и одновременно доступен из основного репозитория и всех связанных worktree.
   - Перед чтением и записью выполняется проверка `os.Lstat` с fail-closed отказом при обнаружении символической ссылки (или симлинка на родительском каталоге файла).
   - Запись выполняется атомарно через `github.com/google/renameio/v2` с правами `0600`.
   - Метаданные очереди (`Reason`, `CommitMessage`) проверяются fail-closed сканером секретов `internal/security.NewScanner()`.

2. **Типизированная модель действий (allowlist без произвольного shell):**
   - Поддерживается ровно 5 типов `OperatorActionKind`:
     - `apply_bundle`: поле `ChangeSlug` (валидация slug `^[a-z0-9][a-z0-9-]*$`, без `/` и `..`).
     - `prune_worktree`: поле `WorktreePath` (путь должен соответствовать существующему связанному, но не основному worktree из `git worktree list --porcelain`, без ведущего `-`), опционально `Force`.
     - `commit_paths`: непустые `Paths` (относительные чистые пути в пределах репозитория, без `..`, без ведущего `-`, без `.git/`, `.env`, `credentials.json`, без симлинков) и непустой `CommitMessage`.
     - `rebuild`: поле `Targets` -- непустое подмножество `{auto, install-local, reload-cp}`.
     - `git_push`: `Remote` (по умолчанию `origin`, шаблон `^[A-Za-z0-9._-]+$`) и `Branch` (валидация `git check-ref-format --branch`, без ведущего `-`); исполняется строго как `git push <remote> <branch>` без `--force`.
   - Валидация (`ValidateOperatorAction`) вызывается как при добавлении (`EnqueueOperatorAction`), так и повторно перед исполнением каждого шага в `ctx apply` (defense in depth).
   - Идемпотентность: повторное добавление действия с тем же каноническим ключом (`Kind` + нормализованные параметры цели) обновляет `Reason` и `CreatedAt` существующей записи без дублирования.

3. **Интерфейс агента (`cmd/ctx/agent_ops_cmd.go`, `cmd/ctx/agent_cmd.go`):**
   - `ctx agent ops add <kind> --reason "..." [...]` -- добавляет типизированное действие в очередь и печатает подсказку оператору (`ctx apply`).
   - `ctx agent ops list [--dir .] [--json]` -- показывает текущую очередь.
   - `ctx agent ops clear [--dir .] [--id <id>]` -- удаляет конкретное действие или очищает очередь.
   - Ни одна подкоманда `ctx agent ops` не выполняет действия из очереди; выполнение остается исключительно за человеческой командой `ctx apply` (блокируемой для агентов политикой `reGovernanceBypassCmd` в `CTX Daemon`).

4. **Единый исполнитель `ctx apply` (`cmd/ctx/apply_cmd.go`, `cmd/ctx/apply_ops.go`):**
   - **Классификаторы пересборки:** в `applyLocalPrefixes` добавляются `internal/backup/`, `internal/contracts/`, `internal/ctxpaths/`, `internal/gitops/`, `internal/hubclient/`, `internal/tui/`, `internal/adrparser/`; в `applyCPPrefixes` добавляются `internal/backup/`, `internal/notify/`, `internal/adrparser/`, `internal/ctxpaths/`.
   - **Единый план (`ApplyPlan`):** дополняется необязательными полями `QueuedActions []ctxclient.OperatorAction` (`json:"queued_actions,omitempty"`) и `PendingBundles []string` (`json:"pending_bundles,omitempty"`). Когда очередь и комплекты пусты, формат вывода и поведение `ctx apply` полностью совпадают с прежним.
   - **Подтверждение перед мутациями очереди:** при наличии непустой очереди с мутирующими шагами (`apply_bundle`, `prune_worktree`, `commit_paths`, `git_push`) и без флага `--yes` (`-y`) команда показывает пронумерованный план и запрашивает подтверждение (`confirmInteractiveOrText` в TTY/stdin или fail-closed ошибка в non-TTY без `--yes` и ввода). Для чисто сборочного `ctx apply` без очереди поведение сохраняется обратно совместимым.
   - **Детерминированный порядок выполнения:**
     1. `apply_bundle` (делегируется проверенным `discoverPendingBundles` + `planBundleCopy` + `executeBundlePlan`);
     2. `prune_worktree` (проверка отсутствия активного `working` lease без `--force`, затем нативный `git worktree remove [--force] <path>`);
     3. `commit_paths` (`git add -- <paths...>` и `git commit -m <msg> -- <paths...>`, чтобы не задеть посторонние индексированные файлы);
     4. пересборка (`make install-local` и/или `make reload-cp` по объединению `PlanApplyActions` от актуального `HEAD` и queued `rebuild`-целей) + обновление `sdd-last-applied-sha` и снятие `rebuild` из очереди;
     5. `git_push` (`git push <remote> <branch>`).
   - **Пошаговая фиксация прогресса:** после каждого успешно завершенного элемента очереди он немедленно удаляется из `sdd-operator-queue.json`, чтобы повторный запуск `ctx apply` после частичного сбоя не повторял уже выполненные шаги.

5. **Интеграция в `ctx brief` / `ctx status` и `AGENTS.md`:**
   - `BriefSummary` (`internal/ctxclient/brief.go`) получает поле `PendingOperatorActions int` (`json:"pending_operator_actions,omitempty"`).
   - `BriefCmd.Run` (`cmd/ctx/core_cmd.go`, используется также в `StatusCmd`) выводит строку `Ожидающие действия оператора: N -> выполните ctx apply`, когда счетчик больше 0.
   - В `AGENTS.md` добавляется краткое правило: агенты обязаны ставить операторские шаги через `ctx agent ops add` и указывать пользователю одну команду `ctx apply`, не создавая временных `.sh`-файлов в репозитории.

## 2. Проверка границ C3 и размеров файлов

- `internal/ctxclient` уже имеет разрешенные импорты `security`, `openspec`, `harness`, `gitops`, `contracts`.
- `cmd/ctx` уже имеет разрешенные импорты `ctxclient`, `harness`, `security`, `contracts`.
- Логика разнесена по компактным модулям (`operator_queue.go`, `agent_ops_cmd.go`, `apply_ops.go`), что сохраняет размер файлов и функций в рамках архитектурных лимитов (`<= 120 LOC` на функцию).

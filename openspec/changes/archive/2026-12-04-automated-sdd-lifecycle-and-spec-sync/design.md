# Проектирование: Автоматический сквозной цикл SDD и синхронизация спецификации от реализации

## Архитектура

### 1. Единый расчет дайджеста активного изменения OpenSpec (`internal/openspec`)

Добавляется функция `openspec.ChangeSpecBundle(repoRoot, changeName string) (body string, sha256Hex string, ok bool)`:
- Читает все каталоги возможностей `openspec/changes/<changeName>/specs/<cap>/spec.md` в отсортированном порядке.
- Собирает каноническое объединенное тело через `"\n\n---\n\n"` + `"\n"` и вычисляет нижнерегистровый SHA-256 hex.
- Используется одновременно в `internal/ctxclient/worktree.go` (`resolveNamedLocalOpenSpec`, `RepinLocalSpec`, `InspectNextStep`) и в `internal/harness/engine.go` (`detectLocalSpecChange`), исключая расхождение формул хеширования.

### 2. Обнаружение расхождения локальной спецификации в `harnessd` и переприкрепление в `ctx`

- В `internal/harness/engine.go`:
  - `detectLocalSpecChange(sess *SessionBinding) (liveSHA string, invalid bool, changed bool)`:
    - Активно только когда `sess.Phase == contracts.PhaseImplement`, `sess.SpecSlug != ""`, `sess.SpecSHA256 != ""`, и `sess.SpecID == ""` (локальное изменение OpenSpec, а не Hub-спецификация), а каталог `openspec/changes/<slug>` существует на диске.
    - Проверяет `openspec.ValidateChange` и сравнивает `liveSHA` из `openspec.ChangeSpecBundle` с `sess.SpecSHA256`.
  - `guidanceFingerprint` включает флаг и короткий `liveSHA` локального расхождения, поэтому при правке `openspec/changes/<slug>/specs/*/spec.md` следующий `BeforeTurn` немедленно инжектирует предупреждение `LOCAL SPEC CHANGED` с инструкцией проверить diff с пользователем и выполнить `ctx spec repin`.
  - В `handleStop` (фаза `implement`) перед проверками и записью `admission.json` проверяется `detectLocalSpecChange`: если локальная спецификация невалидна или изменилась относительно `SpecSHA256`, `handleStop` возвращает `DecisionAllow` со статусом `local_spec_changed_blocks_admission` и причиной, не записывая `admission.json`.
- В `internal/ctxclient/worktree.go` и `cmd/ctx/main.go`:
  - `RepinLocalSpec(worktreeRoot, changeName string) (*harness.SessionBinding, string, error)`: валидирует активное изменение (`changeName` или текущий `binding.SpecSlug`, либо единственное валидное изменение), обновляет `.context/spec.md`, `SpecSHA256`, `SpecApproved=true`, `SpecDrifted=false`, сохраняет `.context/materials/` (`PreserveMaterials: true`) и возвращает старый SHA-256 и обновленную привязку.
  - Команда `ctx spec repin [<change>] --dir <dir>` вызывает `RepinLocalSpec` и печатает старый и новый SHA-256.
  - В `ComputeNextStep` / `InspectNextStep` добавляется `NextStepRepinSpec` (`repin_spec`), который срабатывает в фазе `implement`, когда локальное изменение валидно, но его SHA-256 отличается от закрепленного в сессии.

### 3. Исправление `fetchContextPack`, обзор worktree и вложенные сессии

- В `internal/harness/daemon.go`:
  - Маршрут `fetchContextPack` исправляется на `POST /api/v1/context/pack`.
  - `buildContextPackQuery` дополняется резервным запросом по `sess.RepoName`, чтобы первичный контекст загружался даже в корневом worktree без активного изменения.
- В `internal/harness/engine.go` и `internal/harness/stop_gate.go`:
  - `ensureSessionMaterials` вызывается не только на `SessionStart`, но и на `BeforeTurn` при первом полном guidance (`needFullGuidance`), когда `.context/brief.md` или `.context/materials/` отсутствуют.
  - `InspectLinkedWorktrees(ctx, worktreeRoot, maxItems)` вызывает нативный `git worktree list --porcelain` (таймаут `<= 400ms`), читает для каждого связанного worktree `.context/session.json` (только `phase` и `spec_slug`), активные изменения в `openspec/changes/` и счетчик `done/total` из `tasks.md`.
  - `buildGuidanceBlock` добавляет компактную строку `Linked worktrees/tasks: ...` и сохраняет строгий лимит `<= 1800` байт.
  - `consumePendingAction` при отсутствии маркера в текущей сессии ищет ожидающий маркер по `toolCallID` или FIFO-очереди `toolName` в зарегистрированных вложенных сессиях (`WorktreeRoot` строго внутри `sess.WorktreeRoot + separator`).
  - `findNestedSessionRootForTool` дополнительно распознает безопасные префиксы shell-команд `cd <nested-wt> && ...` и `git -C <nested-wt> ...`, если `<nested-wt>` не содержит `..`, находится внутри `cwd` и содержит `.context/session.json`.
- В `internal/harness/policy.go`:
  - Регулярное выражение `reGovernanceBypassCmd` блокирует в shell-инструментах агента команды `ctx spec approve`, `ctx proposal approve`, `ctx proposal reject` и `ctx audit reconcile`, сохраняя монополию человека-оператора на утверждение и сверку аудита.

### 4. Патч `pi-go` `after_tool`

- В `deploy/docker/patches/pigo-enforcing-hooks.patch` в `BuildAfterToolCallbacks` формируется карта `data`, копирующая `args` (включая `path`, `file_path`, `command`) и накладывающая поля `result` (плюс `error`, если `err != nil`). Это обеспечивает точное совпадение сессии `before_tool` и `after_tool` для вложенных worktree и корректный расчет SHA-256 записанных файлов в `handlePostTool`.

### 5. Единая архивация, `ctx worktree sync` и LaunchAgent

- `ctxclient.ArchiveChange(ctx, client, ArchiveChangeOptions)` объединяет:
  1. `openspec.ArchiveChange(dir, change)`
  2. `ClearArchivedSpecBinding(dir, change)` (с `PreserveMaterials: true`, чтобы не стирать `.context/materials/`)
  3. Вызов `client.SyncSources(ctx, SyncSourcesRequest{})` при `!NoSync && client != nil` с ограниченным таймаутом (5 с) и нефатальным отчетом при недоступности `control-plane`.
- Все три точки архивации (`cmd/ctx/main.go` `SpecArchiveCmd`, `NextStepArchiveChange` и `internal/tui/workbench/operations.go`) переводятся на `ctxclient.ArchiveChange`.
- В `cmd/ctx/main.go` добавляется `ctx worktree sync --dir <dir> [--spec <slug>]` поверх `ctxclient.SyncWorktreeContext`.
- Скрипт `scripts/launch-harnessd-local.sh` безопасно читает `CONTROL_PLANE_TOKEN` из `deploy/docker/.env` (если не задан в окружении) и запускает `harnessd`; `make install-local` на macOS устанавливает и загружает `~/Library/LaunchAgents/io.sdd-harness.harnessd.plist` без хардкода секретов.

## Стратегия верификации

- Модульные тесты в `internal/openspec`, `internal/harness`, `internal/ctxclient`, `cmd/ctx` и `internal/tui/workbench` для каждого сценария спецификации.
- Проверка stdlib-изоляции `cmd/harness-hook` (`go test -race ./cmd/harness-hook/...`).
- Полная проверка репозитория (`make check`) и живая проверка патча `pi-go`, `LaunchAgent` и Docker-стека.

# Design: Завершение проверенной ветки в `ctx agent finish` (`finish-reviewed-changes`)

## Architecture

### 1. Снимок ревью (`internal/ctxclient/review_snapshot.go`)

- Структуры:
  - `ReviewSnapshotEntry`: `Path string`, `Kind string` (`"file"`, `"exec"`, `"symlink"`, `"deleted"`), `SHA256 string`, `LinkTarget string`.
  - `ReviewSnapshot`: `Version int` (`1`), `Branch string`, `HeadSHA string`, `Entries []ReviewSnapshotEntry` (отсортированы по `Path`), `SnapshotSHA256 string` (канонический SHA-256 от `{version, branch, head_sha, entries}`), `CreatedAt time.Time`.
- Хранение: `<wt>/.ctx/review-snapshot.json` (в gitignored-каталоге `.ctx/`, через `harness.StateFilePath(absDir, "review-snapshot.json")`).
- Сбор (`BuildReviewSnapshot(ctx, dir)`):
  - Читает `GitCurrentBranch`, `GitHeadSHA`, `GitStatus`.
  - Исключает только служебные пути harness (`isHarnessArtifactPath`).
  - Для каждого оставшегося пути через `os.Lstat` определяет:
    - не существует (`os.ErrNotExist`) или `D` -> `Kind="deleted"`;
    - `ModeSymlink` -> `Kind="symlink"`, `LinkTarget=os.Readlink(...)`;
    - обычный файл -> `Kind="exec"` при `mode&0o111 != 0`, иначе `"file"`, и `SHA256` содержимого файла.
  - Вычисляет `SnapshotSHA256` и сохраняет через `SaveReviewSnapshot` (атомарная запись).
- Интеграция с `CleanReviewDiff`:
  - После сборки diff вызывает `RecordReviewSnapshot(ctx, dir)` (ошибки записи в read-only каталоге не ломают diff, возвращается `SnapshotSHA256` в строке `# Review snapshot: <short-sha>`).
- Проверка (`VerifyReviewSnapshot(ctx, dir, expected, allowForeignStaged bool)`):
  - Проверяет отсутствие посторонних staged-записей (`X != ' ' && X != '?'` и путь не покрыт снимком/явными `--path` или staged-содержимое отличается от рабочего дерева — `X != ' ' && Y != ' '` или путь вне набора снимка).
  - Сверяет `Branch`, `HeadSHA` и посимвольное совпадение отсортированных `Entries` (`Path`, `Kind`, `SHA256`, `LinkTarget`) с текущим `BuildReviewSnapshot`. При любом расхождении возвращает диагностическую ошибку с точной причиной и путем, не изменяя рабочий каталог и индекс.

### 2. Строгий состав коммита, откат индекса при сбое хука и возобновление (`internal/ctxclient/agent_ops.go`)

- **Новые поля:**
  - `FinishChangeOptions.SnapshotSHA string` (`--snapshot` в `AgentFinishCmd` и `DoneCmd`).
  - `FinishChangeResult`: `SnapshotSHA`, `AlreadyMerged`, `LocalContextSynced`, `LocalSyncWarning`, `BranchDeleted`, `CleanupWarning`, `CompletedStages []string`.
- **Порядок проверок ДО архивации и коммита (fail-closed):**
  1. Проверка имени изменения, ветки (не detached), `SessionBinding`, `LOCAL SPEC CHANGED` (для активного изменения).
  2. Проверка посторонних записей в Git-индексе (`checkForeignStagedEntries`):
     - Если в индексе есть staged-путь (`X != ' ' && X != '?'`), не входящий в разрешенный набор (`snapshot.Entries` или явные `--path`, либо при наличии и staged, и unstaged правок `MM`/`AM` по тому же файлу), отказать до архивации и коммита, сохранив рабочий каталог и индекс.
  3. Проверка снимка ревью:
     - Загрузить снимок из `.ctx/review-snapshot.json` (если есть) и сверить с `--snapshot` (если указан, принимая префикс `>= 8` hex или полный 64-hex).
     - Если `--snapshot` указан, но снимка нет или SHA не совпадает -> отказ.
     - Если изменение уже архивировано (`!activeExists && archived`) и рабочее дерево грязное -> снимок ревью **обязателен**; при отсутствии снимка отказ до коммита.
     - Если снимок присутствует и дерево грязное -> `VerifyReviewSnapshot` обязан пройти 100% (иначе отказ до архивации/коммита).
     - Если дерево уже чистое (повтор после успешного коммита, сбоя merge/sync/cleanup) -> проверка грязного снимка пропускается, повторный коммит не создается (`Committed=false`).
  4. Исправление `wasArchivedInCurrentWorktreeOrBranch`:
     - Вместо `baseSHA == headSHA -> return false` явно проверять, есть ли архивный коммит для `<change>` в истории ветки ИЛИ уже слит ли `HEAD` ветки в `main` (`git merge-base --is-ancestor HEAD main`), возвращая `alreadyMerged=true` и позволяя чисто довести `sync` и `cleanup`!
  5. **Строгий набор коммита:**
     - При наличии проверенного снимка вычисляются `archiveDerivedPaths` (разница файлов под `openspec/changes/<change>/`, `openspec/changes/archive/*-<change>/` и `openspec/specs/` до и после `ArchiveChange`) и коммитятся строго `snapshotPaths ∪ archiveDerivedPaths` (пересечение с `--path`, если указан).
  6. **Восстановление при отказе Git-хука:**
     - Перед `git add` запоминаем пути, которые были НЕ в индексе (`!entry.Staged`).
     - Если `git commit` завершился ошибкой (например, `pre-commit` hook отклонил коммит), аккуратно снимаем индексацию только тех путей, которые мы сами добавили (`git reset -q HEAD -- <addedPaths>`), не трогая рабочее дерево, и возвращаем ошибку с пройденными этапами (`CompletedStages`).
  7. **Безопасное слияние и конфликт:**
     - Если ветка еще не слита в `main` (`!alreadyMerged`): сначала запускаем `GitMergeTreeCheck(ctx, mainRoot, mainBranch, branch)`. При конфликте не трогаем `main`, сохраняем ветку и коммит и возвращаем понятную ошибку с конфликтующими путями. Если `git merge --no-edit` все же вернул конфликт в рантайме, выполняем `git merge --abort` в `mainRoot`, сохраняя ветку.
  8. **Честная синхронизация и очистка:**
     - Проверяем ошибки и `client.SyncSources`, и `SyncWorktreeContext` (заполняем `Synced`, `SyncWarning`, `LocalContextSynced`, `LocalSyncWarning` отдельно; не рапортуем об успехе при ошибке).
     - Проверяем ошибку `git branch -d` (заполняем `BranchDeleted`, `CleanupWarning`).
     - При `--json` и ошибке все равно выводим частичный `FinishChangeResult` в JSON (или понятный прогресс) перед возвратом ошибки.

### 3. CLI и навыки (`cmd/ctx/`, `.agents/skills/sdd-harness/`)

- Добавить флаг `--snapshot` в `AgentFinishCmd` и `DoneCmd`; обновить вывод `AgentFinishCmd.Run` для честного отображения `AlreadyMerged`, `LocalContextSynced`/`LocalSyncWarning`, `CleanupWarning` и пройденных этапов при частичном сбое (в том числе при `--json`).
- Обновить `step-04-review.md` (фиксация `# Review snapshot` через `ctx agent diff`) и `step-05-finalize-and-sync.md` (передача/проверка снимка, повтор при уже созданном архиве, сбое Git-хука, конфликте слияния или прерванной синхронизации).

## Code Map

- `internal/ctxclient/review_snapshot.go` — `ReviewSnapshot`, `BuildReviewSnapshot`, `SaveReviewSnapshot`, `LoadReviewSnapshot`, `VerifyReviewSnapshot`, `RecordReviewSnapshot`.
- `internal/ctxclient/agent_ops.go` — `FinishChangeOptions.SnapshotSHA`, `FinishChangeResult` поля этапов, `checkForeignStagedEntries`, строгий набор `snapshot ∪ archiveDerived`, откат индекса при отказе Git-хука, `GitMergeTreeCheck` + `git merge --abort`, фикс `wasArchivedInCurrentWorktreeOrBranch` для `AlreadyMerged`, честная обработка ошибок `SyncWorktreeContext` и `git branch -d`.
- `cmd/ctx/agent_cmd.go`, `cmd/ctx/human_cmd.go` — флаг `--snapshot`, точный отчет этапов и ошибок синхронизации/очистки.
- `.agents/skills/sdd-harness/step-04-review.md`, `step-05-finalize-and-sync.md` — обновленная процедура снимка ревью и возобновления финализации.
- `internal/ctxclient/agent_ops_test.go`, `cmd/ctx/main_test.go` — unit- и интеграционные тесты всех 4 сценариев `SDD-1` (включая две временные ветки со смежными изменениями).

## Spec Change Log

<!-- Append-only -->
- 2026-12-07 (review loop #1):
  - **Триггер:** находки Blind Hunter + Edge Case Hunter (F4: фабрикация снимка при отсутствии исходного и поломка `--snapshot` при повторе после сбоя хука; F5: регрессия обратной совместимости `SyncWorktreeContext`; F8: преждевременное удаление worktree при сбое синхронизации).
  - **Что исправлено:** (1) пост-архивный снимок сохраняется строго при наличии исходного проверенного снимка и хранит `parent_snapshot_sha256`, принимаемый `MatchSnapshotSHA` на повторе после сбоя Git-хука; (2) `SyncWorktreeContext` сохраняет best-effort обратную совместимость, а `FinishChange` вызывает `SyncWorktreeContextStrict` для честного `LocalContextSynced`/`LocalSyncWarning`; (3) при `--cleanup` и сбое синхронизации удаление worktree/ветки откладывается с `CleanupWarning`, чтобы повтор `ctx agent finish` оставался возможным.
  - **Какого плохого состояния избегаем:** синтеза непроверенного снимка после сбоя хука, невозможности повторить финализацию из-за удаленного worktree и регрессии `ctx next --run` при недоступном `/api/v1/context/pack`.
  - **KEEP:** канонический SHA-256 снимка, `GitMergeTreeCheckRefs` + `git merge --abort`, откат только добавленных командой путей из индекса, `AlreadyMerged` без второго коммита.

## Review Triage Log

<!-- Append-only -->
- 2026-12-07 (review loop #1, `blind+edge`): `intent_gap=0`, `bad_spec=3 (high: 3)`, `patch=9 (high: 5, medium: 3, low: 1)`, `defer=0`, `reject=0`.
  - `addressed_findings`:
    - F1 (`blind+edge`, high, patch): `validateArchivedFinishCommitAllowed` теперь вызывается и при `--merge` без `--commit`.
    - F2 (`blind+edge`, high, patch): проверка симлинков (выход за worktree, `.env`, артефакты harness) и вложенных `.git` выполняется и для автосбора без `--path`; `ReviewSnapshot` хеширует `dir`/submodule.
    - F3 (`blind+edge`, high, patch): пред-индексированные `A ` файлы `openspec/changes/<slug>/` очищаются от фантомного `AD` после `ArchiveChange`, а `commitSpecs` сверяются с `git diff --cached --name-only -z`.
    - F4 (`blind+edge`, high, bad_spec): запрещен синтез пост-архивного снимка при `savedSnap == nil`; добавлен `parent_snapshot_sha256` для повтора с исходным `--snapshot` после сбоя хука; ошибки сохранения снимка не глотаются.
    - F5 (`blind`, high, bad_spec): сохранена обратная совместимость `SyncWorktreeContext`; добавлен `SyncWorktreeContextStrict` для `FinishChange`.
    - F6 (`blind`, high, patch): устранено TOCTOU-окно между `VerifyReviewSnapshot` и `git add`/`git commit` (повторная сверка записей снимка перед индексацией и пост-архивным снимком).
    - F7 (`edge`, high, patch): проверка исполняемого бита приведена к правилам Git (`mode&0o100 != 0`).
    - F8 (`edge`, high, bad_spec): при сбое синхронизации `--cleanup` откладывает удаление worktree/ветки с `CleanupWarning`.
    - F9 (`edge`, high, patch): `checkForeignStagedEntries` отклоняет `D ` + `??` на одном пути, а `FinishChange` проверяет Git/снимок и для архивации без `--commit`.
    - F10 (`blind+edge`, medium, patch): для staged copy (`C `) `OrigPath` не считается измененным/посторонним путем.
    - F11 (`blind+edge`, medium, patch): `wasArchivedInCurrentWorktreeOrBranch` поддерживает `diff-tree -m`, `HEAD^2..HEAD` и `--ancestry-path` без лимита `-n 50`.
    - F12 (`blind+edge`, medium/low, patch): проверка ошибки `rollbackStagedPaths`, запрет пробельного `--snapshot`, сохранение trailing-space и `isHarnessArtifactPath` в `CleanReviewDiff`, повторная проверка ветки `mainRoot`, `EnsureGitExclude` в `SaveReviewSnapshot`, очистка устаревшего снимка при сбое `ValidateAllActive`, единый JSON-формат ошибок при `--json`.
- 2026-12-07 (review loop #2, `blind+edge`): `intent_gap=0`, `bad_spec=0`, `patch=5 (medium: 4, low: 1)`, `defer=0`, `reject=1`.
  - `addressed_findings`:
    - L2-1 (`blind+edge`, medium, patch): `checkForeignStagedEntries` теперь проверяет конфликт `unstagedOrUntracked` по всем путям `entryAffectedPaths(entry)` (закрывает `R  new + ?? old`).
    - L2-2 (`blind+edge`, medium, patch): `clearArchivedStagedAddDeletes` очищает не только `AD`, но и `MD`/`RD`/`CD` под `openspec/changes/<change>/`.
    - L2-3 (`blind`, medium, patch): `preflightFinishCommit` проверяет частичные переименования и несоответствующие `--path` ДО `ArchiveChange` даже при `!mergeRequested`.
    - L2-4 (`edge`, low, patch): `CompletedStages` включает `"sync_control_plane"` и в non-merge ветке, когда `SyncTriggered == true`.
    - L2-5 (`blind`, medium, patch): архивация без `--commit`/`--merge`/`--snapshot` работает и в non-git каталогах и не блокируется на неотслеживаемом `.env`, сохраняя проверку конфликтов, постороннего индекса и существующего снимка ревью.

## Verification Strategy

- `go test -race ./internal/ctxclient/...`:
  - проверенный снимок (`HEAD`, ветка, пути, содержимое, тип/режим `file`/`exec`/`symlink`/`deleted`), отказ при изменении после ревью и при посторонней записи в индексе (с проверкой сохранности правок);
  - уже архивированная ветка: отказ без снимка, успешный коммит со снимком без повторного применения дельт;
  - отказ Git-хука (`pre-commit`): откат индекса, сохранность правок, чистый повтор после починки хука без второго коммита;
  - конфликт слияния на двух временных ветках со смежными изменениями: `main` остается чистым, ветка и коммит сохранены, повтор после разрешения не создает второй коммит;
  - прерванная синхронизация после слияния: повтор распознает `AlreadyMerged`, завершает sync и cleanup без второго коммита;
  - отказ локальной/удаленной синхронизации: точный отчет без ложного сообщения об успехе.
- `go test -race ./cmd/ctx/...`, `ctx agent spec validate`, `ctx agent check` (`go vet ./...`, `go test -race ./...`).

# Design: harnessd-file-overlap-and-sync-main

## Architectural Decisions

1. **In-memory кросс-worktree File-Overlap Guard и peer-метаданные (`internal/harness/file_overlap.go`, `engine.go`, `coedit.go`, `leases.go`, `stop_gate.go`):**
   - В `Engine` добавляются:
     - `touchedFiles map[string]map[string]struct{}` (ключ -- канонический `WorktreeRoot`, значение -- множество нормализованных `relPath`);
     - `touchedPeers map[string]touchedPeerMeta` (кэш `TaskID`, `ActorID`, `AgentKind`, `SessionID`, `RepoName`, `Branch` для worktree, включая обнаруженные на диске в фоне);
     - `touchedSeq uint64` и `touchedWriteSeq map[string]uint64` для защиты от гонки между фоновым сканом и мгновенной записью на `PostToolUse`.
   - Игнорируемые пути: `openspec/changes/...`, `.ctx/...`, `.context/...`, `.agents/...`, `.codex/...`, `.pi-go/...`, `.git/...`.
   - `CheckFileOverlapConflict(sess, req)` работает строго in-memory (<0.1ms, без `os.Stat` и без `git` на горячем пути `PreToolUse`):
     - Проверяет только write-инструменты для не-main worktree в рамках одного `repoGroupKey`.
     - Пропускает сессии с `LeaseReleased == true` или веткой `main`/`master`.
     - Возвращает `status="file_overlap_conflict"` с логическим `WorktreeLogicalKey` (без абсолютных путей хоста); если известен `peer.TaskID`, включает `task=<peer_task_id>`, `agent=<peer_agent>` и готовую команду `ctx agent mail send --task-id <peer_task_id> --kind consult --body "..."` + подсказку `ctx agent merge-sync`.
   - `RefreshTouchedFiles(ctx)` вызывается в `Daemon.syncLeasesOnce` (даже без настроенного `ControlPlaneURL`), сканирует `git status --porcelain=v1 -z -uall` + `git diff --name-only -z <base>...HEAD` с таймаутом 2s, подтягивает `touchedPeerMeta` из `loadSessionFile`, и очищает удаленные/очищенные worktree.
   - `LinkedWorktreeSummary` (`internal/harness/stop_gate.go`) дополняется `TaskID`, а `Engine.buildGuidanceBlock` компактно добавляет в `Linked worktrees/tasks:` `task=<id>` и до 3 затронутых файлов соседа (`files=...`) из in-memory `e.touchedFiles` (строго в пределах бюджета `1800` байт).

2. **Peer-видимость в `ctx agent brief` (`internal/ctxclient/brief.go`, `cmd/ctx/main.go`):**
   - `BriefWorktreeSummary` дополняется полями `TaskID string` и `TouchedFiles []string` (до 6 не-служебных измененных/закоммиченных файлов ветки относительно `main`/`master`).
   - Текстовый вывод `ctx agent brief` выводит `task=<id>` и `files=...` (при наличии), позволяя агенту сразу написать соседу до создания дублирующей ветки.

3. **Доработка `ctx agent merge-sync` (`internal/ctxclient/merge_sync.go`, `cmd/ctx/agent_cmd.go`):**
   - В `MergeSyncResult` добавляется поле `SwitchedToImplement bool`.
   - При чистом слиянии (включая `--continue`): вызывается `ClearReviewSnapshot(absDir)` и best-effort обновляется `.ctx/brief.md` (если `.ctx/session.json` существует).
   - При оставлении конфликтов (`status="conflicts"`): вызывается `ClearReviewSnapshot(absDir)`, и если `.ctx/session.json` находится в `phase=review` с непустым `SpecSlug`, выполняется переход в `phase=implement` (`UpdateWorktreePhaseWithSpec` с безопасным фоллбэком на `SaveSessionBinding` + `MaterializeContext`) и выставляется `SwitchedToImplement=true`.
   - В `AgentMergeSyncCmd` (`cmd/ctx/agent_cmd.go`) печатается уведомление о переводе фазы `review -> implement` и сбросе снимка ревью.

4. **Документация навыка (`.agents/skills/sdd-harness/SKILL.md`):**
   - Зафиксировано правило peer-to-peer координации агентов: проверять `Linked worktrees/tasks` и `ctx agent brief`, при пересечении файлов/задач или `file_overlap_conflict` связываться с соседним агентом через `ctx agent mail send --task-id <peer_task_id> --kind consult` (или `handoff`), а после уведомления о продвижении `main` выполнять `ctx agent merge-sync`.

## Verification Plan

- `internal/harness/file_overlap_test.go`:
  1. Блокировка `file_overlap_conflict` при параллельном редактировании `internal/api/inbox_page.go` с указанием логического `worktree_key`, `task_id` соседа, команды `ctx agent mail send --task-id ...` и БЕЗ утечки путей ФС хоста; разрешение чтения, непересекающегося файла, `openspec/changes/...` и другого репозитория.
  2. Обнаружение правок соседа через `RefreshTouchedFiles`, отображение `task=` и `files=` в `Linked worktrees/tasks:` (`SessionStart`/`BeforeTurn`), и снятие блокировки после очистки или удаления первого worktree.
- `internal/ctxclient/merge_sync_phase_test.go`:
  3. Чистый `MergeSyncWorktree` очищает устаревший `ReviewSnapshot`, оставляет `main` нетронутым; `BuildBrief` возвращает `TaskID` и `TouchedFiles` для связанного worktree.
  4. Конфликт в `MergeSyncWorktree` из `phase=review` оставляет маркеры конфликта в `<wt>`, сбрасывает `ReviewSnapshot`, переводит `.ctx/session.json` в `phase=implement` (`SwitchedToImplement=true`), и после разрешения `--continue` повторно сбрасывает устаревший `ReviewSnapshot` и завершает merge.
- `ctx agent spec validate`, `go vet ./...`, `go test -race ./internal/harness/... ./internal/ctxclient/... ./cmd/ctx/...`.

## Review Pass 1

- Проверено отсутствие дискового/сетевого I/O на горячем пути `CheckFileOverlapConflict` (только in-memory чтение `e.touchedFiles` и `e.touchedPeers`, синхронизация через `RefreshTouchedFiles` с `touchedSeq`/`touchedWriteSeq`).
- Проверено отсутствие утечек абсолютных путей ФС хоста в причинах `file_overlap_conflict`: используется исключительно санитизированный `WorktreeLogicalKey`, `peer.TaskID` и готовая команда `ctx agent mail send --task-id <peer_task_id> --kind consult`.
- Проверена совместимость с уже влитым в `main` `ctx agent merge-sync`: дублирующая команда `sync-main` удалена, существующий `TestMergeSyncWorktreeLifecycleAndGuards` PASS, добавлены сброс `ReviewSnapshot`, обновление `.ctx/brief.md` и авто-перевод `review -> implement` при конфликте.
- Верификация: `openspec validation OK`, `go vet ./...` PASS, `go test -race ./internal/harness/... ./internal/ctxclient/... ./cmd/ctx/... ./cmd/harness-hook/... ./internal/openspec/...` PASS. (В `internal/api` сохраняется сторонний предсуществующий сбой `TestInboxTriageSpecDetailButtonMobileOrderAndH4Anchors` с базового коммита `main`, код `internal/api` в этой ветке не изменялся.)

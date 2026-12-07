# Proposal: harnessd-file-overlap-and-sync-main

## Why

При параллельной работе нескольких агентов и веток в одном репозитории без кросс-worktree защиты и peer-to-peer координации возникают два системных класса сбоев:
1. **Параллельное редактирование одного файла и дублирование работы:** два агента в разных worktree одновременно правят один и тот же файл (например `internal/api/inbox_page.go` или `cmd/ctx/agent_cmd.go`), не видя, какие файлы уже трогает соседний агент и по какому `task_id` с ним связаться, что приводит к дублирующим фичам и конфликтам слияния.
2. **Застревание при синхронизации с `main` из `phase=review`:** существующая команда `ctx agent merge-sync` в `main` корректно делает 3-way автослияние `openspec/specs/*/spec.md` и `--continue`/`--abort`, но не очищает устаревший `ReviewSnapshot`, не обновляет `.ctx/brief.md` после слияния и оставляет worktree в read-only `phase=review` при конфликте, мешая агенту сразу исправить конфликтующие файлы.

## What Changes

1. **In-memory кросс-worktree File-Overlap Guard и peer-to-peer координация в `harnessd` (`remote-sdd-harness`):**
   - `Engine` поддерживает in-memory карту затронутых файлов `touchedFiles` и метаданных соседних сессий `touchedPeers` (обновляется мгновенно на write `PostToolUse` / `recordAgentDirtySnapshot` и асинхронно обновляется из git в `Daemon.syncLeasesOnce`, без дискового I/O на горячем пути `PreToolUse`).
   - При попытке записи (`PreToolUse`) в файл `relPath` (кроме изолированных `openspec/changes/`, `.ctx/`, `.context/`, `.agents/`, `.codex/`, `.pi-go/`), уже измененный другим активным feature worktree того же репозитория, `Engine` отклоняет вызов со статусом `file_overlap_conflict`, указывая логический `worktree_key` (без путей ФС хоста) и при наличии `task_id` соседа -- готовую команду связи `ctx agent mail send --task-id <peer_task_id> --kind consult --body "..."` и подсказку `ctx agent merge-sync`.
   - Блок `Linked worktrees/tasks:` в `buildGuidanceBlock` (`SessionStart` / `BeforeTurn`) компактно показывает `task=<id>` и до 3 затронутых файлов соседних активных worktree из in-memory карты (в пределах бюджета 1800 байт).
2. **Видимость соседних файлов в `ctx agent brief` и доработка `ctx agent merge-sync` (`tui-cli`):**
   - `BriefWorktreeSummary` (`internal/ctxclient/brief.go` + `cmd/ctx/main.go`) добавляет `task_id` и `touched_files` (до 6 измененных/закоммиченных файлов относительно `main`, без служебных путей), чтобы агент до начала работы видел пересечения и адрес соседа.
   - `MergeSyncWorktree` (`internal/ctxclient/merge_sync.go` + `cmd/ctx/agent_cmd.go`) сбрасывает устаревший `ReviewSnapshot` при слиянии/конфликте/`--continue`, best-effort обновляет `.ctx/brief.md` после чистого слияния и автоматически переводит `phase=review` -> `phase=implement` (`SwitchedToImplement=true`) при оставлении конфликтов в `<wt>`.
3. **Правило peer-to-peer координации в навыке `.agents/skills/sdd-harness/SKILL.md`:**
   - Явная инструкция агентам при обнаружении пересечения в `brief`/`Linked worktrees/tasks` или получении `file_overlap_conflict` связываться с соседним агентом через `ctx agent mail send --task-id <peer_task_id> --kind consult` / `handoff`, а после его слияния в `main` синхронизироваться через `ctx agent merge-sync`.

## Boundaries & Constraints

- **Always:** чистый Go 1.26+, нативный `git` через `os/exec` с явными аргументами, нулевой дисковый/сетевой I/O в `CheckFileOverlapConflict`, полная санитизация ключей без абсолютных путей ФС хоста, сохранение 100% обратной совместимости `ctx agent merge-sync` (`--continue`, `--abort`, 3-way OpenSpec merge).
- **Ask First:** любые изменения прав доступа, блокировок `PolicyEngine` для существующих команд чтения/оркестрации или смена контракта CLI-флагов.
- **Never:** не создавать дублирующую CLI-команду `sync-main` рядом с `merge-sync`, не модифицировать основной worktree `main` из `merge-sync`, не утекать пути ФС хоста или секреты в причины отказов и `audit_events`.

## Non-Goals

- Не добавлять новый брокер сообщений поверх уже существующих `ctx agent mail` / `handoff` / SSE `FindWakeTargets`.
- Не менять `cmd/harness-hook` (остается строго на stdlib Go).

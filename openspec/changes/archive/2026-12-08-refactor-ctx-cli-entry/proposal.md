---
wave: 3
depends_on: []
owned_paths:
  - cmd/ctx/
---

# Proposal: Декомпозиция монолитного `cmd/ctx/main.go` на тематические файлы команд (`refactor-ctx-cli-entry`)

## Why

`cmd/ctx/main.go` вырос до 1297 строк и смешивает корневую структуру `CLI`/конфиг/клиент, базовые команды (`brief`, `check`, `start`, `next`, `status`, `sync`, `search`, `pack`), команды `spec`/`proposal` и команды `worktree`/`audit`/`watch`/`open`. Разделение по 4 тематическим файлам внутри `cmd/ctx` делает CLI заметно чище и проще в сопровождении без изменения флагов, вывода и поведения.

## What Changes

Чистая декомпозиция внутри пакета `main` (`cmd/ctx`) без изменения поведения:
1. `cmd/ctx/main.go` — `CLI`, `stdout`/`stderr`, `resolvedConfig`, `effectiveURL`, `client`/`clientForDir`, `main`, `runCLI`.
2. `cmd/ctx/core_cmd.go` — `BriefCmd`, `CheckCmd`, `StartCmd`, `NextCmd`, `StatusCmd`, `SyncCmd`, `SearchCmd`, `PackCmd`.
3. `cmd/ctx/spec_proposal_cmd.go` — `SpecCmd` (и все подкоманды), `ProposalCmd` (и все подкоманды), `printArchiveResult`, `shortHex`.
4. `cmd/ctx/worktree_audit_cmd.go` — `WorktreeCmd` (и подкоманды + `syncWorktreeTaskStageBestEffort`), `AuditCmd`, и оставшиеся команды в конце `main.go` (`WatchCmd`, `OpenCmd` и др.).

## Boundaries & Constraints

- **Always:** строго нулевое изменение CLI-флагов, форматов JSON/текста, кодов возврата и поведения; `go test -count=1 ./cmd/ctx/...` обязан проходить полностью.
- **Ask First:** любое изменение имен флагов или подкоманд.
- **Never:** не менять логику команд при переносе между файлами.

## Non-Goals

- Перенос `cmd/ctx` в `internal/cli` или изменение CLI-контрактов.

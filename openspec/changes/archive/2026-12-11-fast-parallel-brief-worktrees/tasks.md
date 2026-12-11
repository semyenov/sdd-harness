# Tasks: fast-parallel-brief-worktrees

- [x] 1. Обновить `internal/ctxclient/worktree.go`: перевести `ListWorktrees` на параллельное обогащение worktree (`8` воркеров) с сохранением порядка и добавить `listWorktreesWithOptions(..., includeGitStatus bool)`.
- [x] 2. Обновить `internal/ctxclient/brief.go`: добавить легкое чтение прогресса задач `listOpenSpecChangesLight` (без `openspec.ValidateChange`/`WalkDir`), приоритизацию локальных `.worktrees/` и активных фаз `prioritizeLinkedWorktrees`, и ограниченный параллельный `GitStatus` в компактном режиме (`!full`).
- [x] 3. Написать герметичные тесты в `internal/ctxclient/brief_perf_test.go`, выполнить `go test -race`, `go vet`, `golangci-lint`, `spec validate`, `arch check` и провести ревью.

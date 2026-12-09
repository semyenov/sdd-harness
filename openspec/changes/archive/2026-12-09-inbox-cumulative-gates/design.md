# Design: inbox-cumulative-gates

## Architecture

Фильтрация Входящих по параметру `gate` выполняется централизованно в `buildUnifiedInbox` (`internal/api/task_mail_inbox.go`), который используется:
- HTML-страницей `/inbox` и подсчётом счётчиков вкладок (`mineCount`, `waitingCount`, `allCount`) в `internal/api/inbox_page.go`;
- REST API `GET /api/v1/inbox` в `internal/api/task_mail_messages.go`.

Для кумулятивного порога вводится вспомогательная функция `matchesGateFilter(itemGate, gateFilter string) bool`, использующая `gatePriorityRank`:
- `gateFilter == ""` -> `true` (все уровни `L0`-`L3`);
- `gateFilter == store.GateLevelL0` -> `itemGate == store.GateLevelL0`;
- `gateFilter == store.GateLevelL1` -> `gatePriorityRank(itemGate) >= gatePriorityRank(store.GateLevelL1)` (`L1`, `L2`, `L3`);
- `gateFilter == store.GateLevelL2` -> `gatePriorityRank(itemGate) >= gatePriorityRank(store.GateLevelL2)` (`L2`, `L3`);
- `gateFilter == store.GateLevelL3` -> `itemGate == store.GateLevelL3`.

Для `repo.ListActionPages`:
- При `gateFilter == store.GateLevelL3` в `store.ActionPageFilter.GateLevel` передаётся `store.GateLevelL3` (точное совпадение).
- При `gateFilter == store.GateLevelL1` или `store.GateLevelL2` (или `""`) в `store.ActionPageFilter.GateLevel` передаётся `""`, а отбор по порогу выполняется через `matchesGateFilter(gateLvl, gateFilter)` после нормализации пустого `p.GateLevel` в `L2`. ACL (`EnforceACL: true`) и `Query` продолжают выполняться на уровне store до `LIMIT`.

Для `review` (уровень `L2`), `handoff` (уровень `L2`) и `thread` (`L1` или `L0`) применяется та же `matchesGateFilter`.

## Code Map

- `internal/api/task_mail_inbox.go` -- добавить `matchesGateFilter` и применить её к `action_page`, `review`, `thread` и `handoff` в `buildUnifiedInbox`.
- `internal/api/inbox_triage_test.go` -- добавить тест `TestInboxCumulativeGateFilter`, проверяющий `/inbox` и `/api/v1/inbox` для `gate=""`, `gate=L1`, `gate=L2`, `gate=L3`.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

## Verification Strategy

- `ctx agent spec validate --dir .worktrees/feat-inbox-cumulative-gates --change inbox-cumulative-gates`
- `go vet ./...`
- `go test -race ./internal/api/...`

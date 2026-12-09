# Tasks: inbox-cumulative-gates

## Phase 1: Implementation

- [x] **1.1 Реализовать кумулятивную фильтрацию по уровню гейта в `buildUnifiedInbox`**
  - Добавить `matchesGateFilter` в `internal/api/task_mail_inbox.go` и применить её для `action_page`, `review`, `thread` и `handoff`.
- [x] **1.2 Добавить тесты кумулятивного фильтра и выполнить верификацию**
  - Добавить тесты в `internal/api/inbox_triage_test.go` для всех уровней (`""`, `L1`, `L2`, `L3`) и проверить через `go vet ./...` и `go test -race ./internal/api/...`.

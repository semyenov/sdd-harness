# Tasks: fix-done-task-lease-cleanup-and-proposals

- [x] **1.1 Автоматически освобождать `agent_leases` при переводе задачи в `done`/`archived`** -- обновить `UpdateTask` в `internal/store/tasks_sessions_memory.go` и `internal/store/tasks_sessions_postgres.go`.
- [x] **1.2 Скрывать `LiveAgent` у завершенных/архивных задач на `/tasks` и помечать зависшие `publishing`-предложения (>5 мин) как `Публикация прервана`** -- обновить `internal/api/tasks_page.go` и `internal/api/decision_actions.go`.
- [x] **1.3 Добавить автотесты и выполнить верификацию** -- покрыть оба сценария в `internal/store/tasks_sessions_test.go` и `internal/api/editorial_ui_test.go`, прогнать `go vet` и `go test -race ./internal/store/... ./internal/api/...`.

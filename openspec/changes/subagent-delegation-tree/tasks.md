# Tasks: Дерево делегирования родитель -> субагент и sub-leases в /agents

## 1. База данных и слой хранения (`internal/store/`)
- [ ] 1.1 Добавить goose-миграцию для колонок `parent_worktree_key`, `parent_session_id`, `role` и частичного индекса `idx_agent_leases_parent_worktree_key` в таблице `agent_leases`.
- [ ] 1.2 Обновить SQL-запросы (`sqlc` / `pg_agent_leases.go`) и `MemoryStore` (`memory_agent_leases.go`) для сохранения, чтения и фильтрации по `parent_worktree_key`, `parent_session_id`, `role`.
- [ ] 1.3 Обновить `AgentLease`, `AgentLeaseFilter` и `AgentLease.Normalize()` в `internal/store/agent_leases.go`, включая проверку самоссылки, формата `role` и защиту от циклов в цепочке предков.
- [ ] 1.4 Добавить unit-тесты для `MemoryStore` и интеграционные тесты для PostgreSQL 17 (`make test-postgres`) на сохранение иерархии, фильтрацию по `parent_worktree_key` и отклонение циклов.

## 2. HTTP API (`internal/api/agent_leases.go`)
- [ ] 2.1 Расширить `LeaseHeartbeatInput`, `LeaseTakeoverInput`, `ListLeasesInput` полями `parent_worktree_key`, `parent_session_id`, `role`.
- [ ] 2.2 Добавить `role` в `scanLeaseTextFields` и новые поля в payload событий `EventAgentLeaseUpdated`.
- [ ] 2.3 Добавить API-тесты для `POST /api/v1/leases/heartbeat`, `POST /api/v1/leases/takeover` и `GET /api/v1/leases?parent_worktree_key=...`, включая проверку 422 при цикле или невалидной роли.

## 3. CLI (`cmd/ctx/agent_lease.go`)
- [ ] 3.1 Добавить флаги `--parent-key` и `--parent-session` (с фоллбэком на `SDD_PARENT_WORKTREE_KEY` и `SDD_PARENT_SESSION_ID`) в `ctx agent lease register` и передавать `role`, `parent_worktree_key`, `parent_session_id` в API.
- [ ] 3.2 Обновить текстовый вывод `ctx agent lease list` для отображения дерева родитель -> субагенты с ролями и пометкой неактивного родителя.
- [ ] 3.3 Добавить герметичные CLI-тесты для `register` и `list` (дерево и `--json`).

## 4. Web UI `/agents` (`internal/api/agents_page.go`, `internal/api/views/agents.templ`)
- [ ] 4.1 Расширить view-модели `activeAgentLeaseView`, `agentCardView`, `views.AgentCard` полями `ParentWorktreeKey`, `ParentSessionID`, `Role`, `IsOrphanSubagent`, `Children`.
- [ ] 4.2 Реализовать сборку дерева делегирования и фильтрацию с сохранением родительского контекста в `handleGetAgentsHTML`.
- [ ] 4.3 Обновить `internal/api/views/agents.templ` (и перегенерировать `*_templ.go`) для отображения бейджа роли, статуса осиротевшего субагента и вложенного списка sub-leases с кнопкой освобождения.
- [ ] 4.4 Добавить HTTP/HTML-тесты для `GET /agents` (дерево родитель -> субагенты, фильтры `waiting`/`conflicts`, осиротевший субагент, ACL для `waiting_page_id` дочернего lease).

## 5. Верификация
- [ ] 5.1 Прогнать `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) и `ctx agent arch check --dir .`.
- [ ] 5.2 Проверить миграции и store-тесты на одноразовом PostgreSQL 17 (`SDD_TEST_POSTGRES_DSN=... make test-postgres`) и удалить временный контейнер.

# Capability: tui-cli

## MODIFIED Requirements

### Requirement: Команды публикации и чтения страниц действий в ctx agent page
The `ctx agent` CLI namespace SHALL provide `ctx agent page create`, `ctx agent page get`, `ctx agent page list`, and `ctx agent page wait --id <uuid> [--timeout 10m]` so an agent in any SDD phase can publish an immutable action page, wait asynchronously over `recovery.v1` SSE for the human response (preserving server `Stream-Epoch`, recovering from `409 replay_gap`/`stream_reset`, failing fast on terminal `401`/`403`/`404`/`426`, and rechecking state on reconnect), and immediately wake up with the recorded JSON choice.

#### Scenario: Фоновое ожидание через ctx agent page wait пробуждается сразу после выбора в браузере
- **GIVEN** открытая страница `ActionPage` и запущенная команда `ctx agent page wait --id <uuid> --timeout 10s`
- **WHEN** человек в браузере отправляет выбор на `POST /p/{id}/respond`
- **THEN** `ctx agent page wait` немедленно получает событие `action_page.responded` по SSE, забирает полную запись через `GET /api/v1/pages/{id}`, выводит JSON с `page`, `page_path` и `page_url` и завершается с кодом `0`.

#### Scenario: Немедленный возврат для уже отвеченной страницы и таймаут для открытой
- **GIVEN** уже отвеченная страница `P1` и открытая страница `P2` без ответа
- **WHEN** выполняются `ctx agent page wait --id <P1>` и `ctx agent page wait --id <P2> --timeout 150ms`
- **THEN** для `P1` команда сразу возвращает JSON с ответом и кодом `0`, а для `P2` завершается с ошибкой таймаута.

### Requirement: Frictionless Governance Approval and Web Portal Shortcut
The `ctx` CLI SHALL preserve `ctx approve` and `ctx reject` for governance approvals while removing the legacy `ctx web` Web Portal shortcut, the `Web Portal:` status line in `ctx status`, and the `"web"` menu item in `inlinehelper`, because all browser interactions are served through direct per-action page URLs (`/p/{id}` and `/review/{id}`).

#### Scenario: Удаление ctx web и строки Web Portal при сохранении ctx approve и ctx reject
- **GIVEN** собранный бинарник `ctx` после удаления legacy Web-панели
- **WHEN** пользователь запускает `ctx status` или просматривает `ctx --help`
- **THEN** вывод не содержит команды `web` и строки `Web Portal:`, а команды `ctx approve`, `ctx reject` и `ctx agent page` продолжают работать.

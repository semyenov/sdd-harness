# Capability: remote-sdd-harness

## ADDED Requirements

### Requirement: Безопасная телеметрия живой активности и прогресса tasks.md в agent_leases и harnessd heartbeat
`harnessd` SHALL record a safe in-memory `LastActivitySummary` on each allowed `EventPreTool` and successful `EventPostTool` call containing ONLY the sanitized tool name plus either the worktree-relative POSIX file path for file tools (omitting paths outside `worktreeRoot`) or the safe binary name and at most one safe subcommand token for shell tools (`run_command`, `bash`), MUST NEVER include raw tool arguments, flag values, tokens, prompts, or host absolute paths, and SHALL asynchronously send `activity_summary` (max 160 runes, control characters stripped) and `task_progress` (max 32 runes, `N/M` from `tasks.md` via `countChangeTasks`) in `POST /api/v1/leases/heartbeat`. `control-plane` SHALL persist `activity_summary` and `task_progress` in `agent_leases` (both `PGStore` and `MemoryStore`), validate and scan them fail-closed for secrets/PII, preserve existing values for backward compatibility when an older client omits them on a same-owner heartbeat, and clear them on lease release or takeover by a new owner.

#### Scenario: Безопасное формирование activity_summary без утечки аргументов, секретов и путей хоста
- **GIVEN** активная сессия `harnessd` в worktree `feat-agent-live-activity-ui` получает разрешенные вызовы `edit_file` с путем внутри worktree (`internal/api/agent_leases.go`), `read_file` с абсолютным путем вне worktree (`/etc/passwd`) и `run_command` с командой `go test -v -run TestFoo ./internal/api --flag=redacted-value`
- **WHEN** `Engine` обрабатывает эти события `EventPreTool` / `EventPostTool`
- **THEN** для `edit_file` сохраняется `edit_file internal/api/agent_leases.go`, для `read_file` вне worktree сохраняется только `read_file` без пути хоста, а для `run_command` сохраняется `run_command go test` без флагов, аргументов и секрета.

#### Scenario: Асинхронная передача activity_summary и task_progress и обратная совместимость со старыми клиентами
- **GIVEN** в worktree существует `openspec/changes/demo/tasks.md` с 2 выполненными и 4 невыполненными задачами (`2/6`), а `SessionBinding.LastActivitySummary` равно `edit_file internal/api/server.go`
- **WHEN** `harnessd` выполняет `syncLeasesOnce`, отправляя `POST /api/v1/leases/heartbeat`, а затем старый клиент того же владельца (`actor_id` + `session_id`) отправляет heartbeat без полей `activity_summary` и `task_progress`
- **THEN** первый heartbeat сохраняет в `agent_leases` `activity_summary="edit_file internal/api/server.go"` и `task_progress="2/6"`, второй heartbeat от старого клиента возвращает `200 OK` и сохраняет прежние значения, а `POST /api/v1/leases/release` очищает оба поля.

#### Scenario: Fail-closed отклонение секретов, PII и невалидного task_progress в heartbeat
- **GIVEN** авторизованный агент отправляет `POST /api/v1/leases/heartbeat` с секретным токеном или email/PII в `activity_summary`, либо с невалидным `task_progress` (например, `invalid` или `7/3`)
- **WHEN** `control-plane` обрабатывает запрос
- **THEN** запрос отклоняется fail-closed со статусом `422 Unprocessable Entity` (или `503 Service Unavailable`, если сканер недоступен), и данные в `agent_leases` не изменяются.

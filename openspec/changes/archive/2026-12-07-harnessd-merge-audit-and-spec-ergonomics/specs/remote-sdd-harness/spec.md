# Capability: remote-sdd-harness

## ADDED Requirements

### Requirement: Изоляция read-only инструментов и read-only shell-команд от crash-блокирующих маркеров аудита
`harnessd` `Engine` MUST NOT создавать crash-блокирующий `PendingActionMarker` на диске для строго read-only инструментов (`read_file`, `view_file`, `list_dir`, `find_by_name`, `grep_search`, `grep`, `glob`, `list_resources`, `read_resource` и read-only MCP-инструментов) и для консервативно классифицированных read-only shell-команд без перенаправлений вывода, подстановок команд и мутирующих флагов (включая `docker ps|images|logs|inspect`, `git status|diff|log|show|rev-parse|merge-tree|worktree list`, `ls`, `cat`, `head`, `tail`, `grep`, `rg`, `find` без `-delete`/`-exec`, `wc`, `stat`). Для таких read-only вызовов `Engine` SHALL продолжать выполнять полную оценку `PolicyEngine` и надежную запись `AuditEvent` в `AuditSpool` на `PreToolUse` и `PostToolUse`. Все мутирующие файловые/shell-вызовы и любые неклассифицированные shell-команды MUST сохранять создание и проверку `PendingActionMarker` в режиме fail-closed.

#### Scenario: Отмена или сбой read-only вызова не создает блокирующий маркер аудита
- **GIVEN** `Engine` подключен к `AuditSpool`
- **WHEN** поступают разрешенные `PreToolUse` для `read_file` (внутри worktree или для разрешенного файла схемы MCP вне worktree) и `run_command` с `docker ps` и `git status`, после чего `PostToolUse` не приходит и `AuditSpool` перезапускается
- **THEN** события аудита записаны в `AuditSpool`, каталог `markers/` остается пустым и сессия не блокируется ошибкой `unresolved pre-action audit marker`

#### Scenario: Мутирующие и неклассифицированные shell-команды сохраняют fail-closed маркеры аудита
- **GIVEN** `Engine` подключен к `AuditSpool`
- **WHEN** поступает разрешенный `PreToolUse` для `edit_file`, `run_command` с `go test ./...`, `docker ps > out.txt` или `echo $(id)` без последующего `PostToolUse`, после чего `AuditSpool` перезапускается
- **THEN** на диске присутствует неразрешенный `PendingActionMarker` и последующий контролируемый `PreToolUse` отклоняется с `DecisionDeny` (`status=audit_unavailable`)

### Requirement: Автозахват освобожденного worktree lease на мутирующем PreToolUse
When a worktree has no active local owner (for example, immediately after a claim-ready `ctx agent lease takeover` or `lease release`), `harnessd` `Engine` SHALL allow a mutating `PreToolUse` from a valid agent session (`req.Agent` and `req.SessionID`) and SHALL immediately bind local ownership (`LastAgentKind`, `LastHookSessionID`, `LeaseReleased=false`, `IsBusy=true`) to that calling session and signal `OnLeaseDirty` so subsequent heartbeats propagate the real session ID to `control-plane` and protect the worktree from concurrent sessions.

#### Scenario: Вызывающая агентская сессия закрепляет lease на первом мутирующем вызове без самоблокировки
- **GIVEN** локальный владелец worktree очищен после `ctx agent lease takeover` без `SDD_SESSION_ID`
- **WHEN** сессия `agy`/`sess-real-1` выполняет `PreToolUse` для `edit_file`, а затем параллельная сессия `codex`/`sess-other-2` пытается выполнить `edit_file` в том же worktree
- **THEN** вызов `agy`/`sess-real-1` получает `DecisionAllow` и становится владельцем worktree, а вызов `codex`/`sess-other-2` отклоняется с `DecisionDeny` (`status=lease_conflict`)

### Requirement: Точечное разрешение правки конфликтующих файлов при активном MERGE_HEAD в не-main worktree
When a worktree is on a non-`main`/`master` branch, its SDD phase is not `review`, and Git `MERGE_HEAD` is active in that worktree, `harnessd` `PolicyEngine` SHALL allow write tools (`isWriteTool`) strictly for paths currently listed as unmerged conflict files in Git (`MergeConflictPaths`), while continuing to enforce worktree path boundaries, sensitive-file blocks, and normal SDD phase rules for all non-conflicting files. In `main`/`master` worktrees or in `phase=review`, `MERGE_HEAD` MUST NOT relax any write restrictions.

#### Scenario: Разрешение правки только unmerged-файла в feat-worktree после архивации в phase=spec
- **GIVEN** worktree на ветке `feat/demo` находится в `phase=spec` (после архивации изменения) и имеет активный `MERGE_HEAD` с конфликтом в файле `internal/app.go`
- **WHEN** агент вызывает `edit_file` для `internal/app.go`, а затем `edit_file` для неконфликтующего `internal/other.go`
- **THEN** `edit_file` для `internal/app.go` получает `DecisionAllow`, а `edit_file` для `internal/other.go` отклоняется с `DecisionDeny` правилом `spec-only-spec-paths`

#### Scenario: Ветка main и фаза review никогда не ослабляют запрет записи при MERGE_HEAD
- **GIVEN** worktree находится на ветке `main` (либо в `phase=review` на ветке `feat/demo`) и содержит активный `MERGE_HEAD` с unmerged-файлом `internal/app.go`
- **WHEN** агент вызывает `edit_file` для `internal/app.go`
- **THEN** `PolicyEngine` отклоняет вызов с `DecisionDeny`

### Requirement: Семантический 3-way merge базовых спецификаций OpenSpec по блокам требований
`internal/openspec` SHALL provide deterministic 3-way semantic merging (`MergeBaselineSpec3Way`) for `openspec/specs/<capability>/spec.md` keyed by normalized `### Requirement:` headings. Independent `ADDED` requirements from both branches, non-overlapping `MODIFIED`/`REMOVED` requirements, and identical concurrent additions SHALL merge cleanly into canonical baseline format passing `ValidateSpecMarkdown`. Conflicting modifications to the same `### Requirement:`, modify-vs-remove conflicts on the same requirement, or divergent heading/preamble edits MUST fail closed by returning `Clean=false` with the exact conflicting requirement titles.

#### Scenario: Независимые ADDED требования из двух параллельных веток объединяются без конфликта
- **GIVEN** общая база `openspec/specs/tui-cli/spec.md` содержит `### Requirement: Base Req`, ветка `ours` добавила `### Requirement: Feature A`, а ветка `theirs` добавила `### Requirement: Feature B`
- **WHEN** вызывается `MergeBaselineSpec3Way(base, ours, theirs, "tui-cli")`
- **THEN** возвращается `Clean=true` и канонический документ, содержащий `Base Req`, `Feature A` и `Feature B`, проходящий `ValidateSpecMarkdown`

#### Scenario: Конфликтующие правки одного и того же требования останавливаются fail-closed
- **GIVEN** обе ветки `ours` и `theirs` по-разному изменили текст требования `### Requirement: Shared Req` относительно `base`
- **WHEN** вызывается `MergeBaselineSpec3Way(base, ours, theirs, "tui-cli")`
- **THEN** возвращается `Clean=false` и список конфликтов содержит `Shared Req`

# Design: harnessd-merge-audit-and-spec-ergonomics

## Architecture

Изменение охватывает четыре независимых, но взаимодополняющих контура в `internal/harness/`, `internal/openspec/`, `internal/ctxclient/` и `cmd/ctx/`.

### 1. Read-only audit isolation (`internal/harness/policy.go`, `internal/harness/engine.go`)

**Корневая причина в текущем коде:**
- В `internal/harness/engine.go` (`Engine.Handle`, `EventPreTool`) `spool.WritePendingMarker(...)` вызывается для каждого разрешенного вызова, если `!isOrchestrationTool(req.ToolName) && !exemptCtxAgent`.
- Read-only инструменты (`read_file`, `list_dir`, `grep_search`, `find_by_name` и др.) и read-only shell-команды (`docker ps`, `git status`, `grep`) создают `PendingActionMarker` на диске. При отмене/ошибке вызова до `PostToolUse` маркер остается на диске и при следующем сканировании/рестарте блокирует сессию.

**Решение:**
- В `internal/harness/policy.go` добавляются функции:
  - `isReadOnlyTool(tool string) bool` -- явный allowlist строго read-only не-shell инструментов (`read_file`, `view_file`, `view_file_outline`, `view_code_item`, `list_dir`, `find_by_name`, `grep_search`, `grep`, `glob`, `search_web`, `read_url_content`, `list_resources`, `read_resource`, `read`, `list`, `tree`, `find`, `search`, `rule_search`, `session_history`, `health`, `sdd_get_context_pack`, `sdd_get_spec`, `sdd_list_decisions`, `sdd_search_context`). Всегда возвращает `false` для `isWriteTool` и `isShellTool`.
  - `isReadOnlyShellCommand(cmd string) bool` -- консервативный fail-closed классификатор:
    1. Отклоняет (`false`) пустую строку, подстановки команд (`` ` ``, `$(`), любые перенаправления ввода/вывода кроме безопасных `2>&1`, `>/dev/null`, `2>/dev/null`, а также любые совпадения с `reDestructiveCmd`, `reCredReadCmd`, `reMutatingCmd`, `reLeaseMutatingExtra`.
    2. Разбирает команду на сегменты верхнего уровня по `|`, `&&`, `||`, `;` и переносам строк (с учетом кавычек и экранирования).
    3. Для каждого сегмента пропускает префиксные присваивания `KEY=VAL` и одиночный `cd <dir>`, затем требует, чтобы исполняемая команда входила в строгий read-only allowlist:
       - `git` (с опциональными `-C <dir>`, `--no-pager`): `status`, `diff`, `log`, `show`, `rev-parse`, `merge-base`, `merge-tree`, `ls-files`, `ls-tree`, `cat-file`, `rev-list`, `describe`, `worktree list`, а также `branch`/`tag`/`remote` без мутирующих флагов (`-d`, `-D`, `-m`, `-M`, `-f`, `add`, `remove`, `set-url`, `rename`, `prune`).
       - `docker`: `ps`, `images`, `logs`, `inspect`, `stats`, `version`, `info`, `network ls`, `volume ls`, `compose ps`, `compose logs`, `compose config`.
       - Read-only утилиты: `ls`, `cat`, `head`, `tail`, `grep`, `egrep`, `fgrep`, `rg`, `find` (без `-delete`, `-exec`, `-execdir`, `-ok`, `-okdir`), `wc`, `stat`, `file`, `pwd`, `which`, `type`, `uname`, `date`, `ps`, `lsof`, `env`, `printenv`, `echo`, `printf`, `sort`, `uniq`, `cut`, `tr`, `diff`, `shasum`, `sha256sum`, `md5sum`, `jq`, `sed` (без `-i`), `go` (`version`, `env`, `list`, `doc`).
    4. Любая команда вне allowlist (`go test`, `go build`, `rm`, `git commit`, `docker rm`, произвольные скрипты) возвращает `false` и остается под полным fail-closed контролем маркеров.
  - `isReadOnlyAuditExemptCall(toolName string, toolArgs map[string]any) bool` объединяет `isReadOnlyTool` и `isShellTool && isReadOnlyShellCommand`.
- В `internal/harness/engine.go`:
  - На `EventPreTool`: при `resp.Decision == hookwire.DecisionAllow` не создавать `PendingActionMarker`, если `isOrchestrationTool || exemptCtxAgent || isReadOnlyAuditExemptCall`. Оценка `PolicyEngine` и обязательная запись `AuditEvent` через `spool.EnqueueEvent(auditEv)` (с fail-closed отказом при ошибке записи) сохраняются полностью.
  - На `EventPostTool`: если `isOrchestrationTool || exemptCtxAgent || isReadOnlyAuditExemptCall`, проверять наличие существующего маркера только по `toolCallID` (для обратной совместимости), а при его отсутствии записывать событие напрямую через `spool.EnqueueEvent(auditEv)` без ожидания маркера и без выставления `MarkSessionBlocked`.
  - `CheckGateBlocked` продолжает блокировать файловые и shell-инструменты (включая read-only) и `Stop`, если сессия уже заблокирована неразрешенным маркером мутирующего действия.

### 2. `ctx agent lease takeover` без самоблокировки (`cmd/ctx/agent_lease.go`, `internal/harness/engine.go`)

**Корневая причина в текущем коде:**
- В `cmd/ctx/agent_lease.go` (строки 89-95, 121-128) при отсутствии `--session-id` и `SDD_SESSION_ID` генерируется `sessionID = "cli-" + uuid.NewString()[:12]`, который записывается в `control-plane` и `.ctx/session.json`. Вызывающая агентская сессия (`agy`/`codex`/`pi-go`) имеет другой `req.SessionID` и немедленно получает `lease_conflict`.

**Решение:**
- В `cmd/ctx/agent_lease.go`:
  - Порядок определения реального `session_id`: явный `--session-id`, затем переменные окружения `SDD_SESSION_ID`, `AGY_CONVERSATION_ID`, `CODEX_SESSION_ID`, `PI_SESSION_ID`.
  - Если реальный `session_id` найден: выполняется существующий `POST /api/v1/leases/takeover` с этим `session_id` и сохранение в `.ctx/session.json`.
  - Если реальный `session_id` не найден (типичный запуск из shell-инструмента агента): синтетический `cli-*` НЕ генерируется. Вместо этого выполняется **claim-ready takeover**:
    1. Отправляется `POST /api/v1/leases/release` на `control-plane` (сохраняя серверную RBAC-проверку "тот же актор или admin"; ответ `404 Not Found` трактуется как отсутствие удаленного lease). При `403 Forbidden` команда завершается ошибкой fail-closed без изменения `.ctx/session.json`.
    2. Локально в `.ctx/session.json` очищаются `AgentConversationID` и `AgentConversationOwner` (сохраняя `Branch`, `Phase`, `TaskID` и остальные поля).
    3. Выводится понятное сообщение о том, что lease освобожден для немедленного захвата текущей агентской сессией на следующем действии.
- В `internal/harness/engine.go`:
  - При `EventPreTool` с `isMutatingToolCall(req.ToolName, req.ToolArgs)` и отсутствии активного владельца (`!hasActiveOwner`) и непустых `req.Agent`/`req.SessionID`, `Engine.Handle` сразу закрепляет локальное владение за вызывающей сессией (`sess.LastAgentKind = req.Agent`, `sess.LastHookSessionID = incomingHookSession`, `sess.LeaseReleased = false`, `sess.IsBusy = true`, `sess.LastActiveAt = now`, `leaseChanged = true`), что синхронизируется с `control-plane` через `leaseLoop`. Это позволяет агенту продолжить правки в том же самом ходе (до следующего `BeforeTurn`) без самоблокировки и с немедленной защитой от других параллельных агентов.

### 3. Безопасное разрешение merge-конфликтов в `feat/*` worktree (`internal/ctxclient/merge_sync.go`, `cmd/ctx/agent_cmd.go`, `internal/harness/policy.go`, `internal/harness/engine.go`)

**Корневая причина в текущем коде:**
- `ClearArchivedSpecBinding` (`internal/ctxclient/worktree.go`) переводит worktree в `phase=spec` при архивации. После `ctx agent finish` без `--merge` (или при провале `--merge` на конфликте) worktree оказывается в `phase=spec` без активного изменения, где `PolicyEngine` блокирует и `git merge`, и правки конфликтующих файлов кода.

**Решение:**
- **Команда `ctx agent merge-sync`** (`cmd/ctx/agent_cmd.go`, `internal/ctxclient/merge_sync.go`):
  - Входит в чистое пространство `ctx agent ...` (`isPureCtxAgentCommand`), поэтому разрешена `PolicyEngine` без ослабления общих правил shell.
  - Флаги: `--dir` (default `.`), `--base` (default автоопределение `main`/`master`), `--continue`, `--abort`, `--json`.
  - **Инвариант безопасности:** fail-closed отказ, если целевой worktree находится на ветке `main`/`master` или в detached HEAD или является основным корнем репозитория.
  - **Запуск слияния (по умолчанию):**
    1. Проверяет отсутствие активного `MERGE_HEAD` и отсутствие незакоммиченных неслужебных файлов (`filterUntrackedHarnessDirs`).
    2. Выполняет `git merge --no-commit --no-ff <base>` через `runGit`.
    3. Если есть конфликты, для каждого unmerged-файла вида `openspec/specs/<cap>/spec.md` пытается выполнить семантический 3-way merge (`openspec.MergeBaselineSpec3Way`) по стадиям индекса `:1:`, `:2:`, `:3:`; при чистом разрешении записывает файл и индексирует его `git add -- <path>`.
    4. Если неразрешенных конфликтов не осталось -- создает коммит `git commit --no-edit` (уважая Git-хуки, без `--no-verify`) и возвращает `status="merged"`.
    5. Если остались реальные конфликты -- оставляет `MERGE_HEAD` активным в `feat/*`, возвращает `status="conflicts"` со списком `conflict_files` и инструкцией исправить только эти файлы и выполнить `ctx agent merge-sync --dir <wt> --continue` (или `--abort`).
  - **`--continue`:** проверяет наличие `MERGE_HEAD`, получает список unmerged-файлов (`isUnmergedGitCode`), проверяет отсутствие маркеров конфликта (`<<<<<<<`, `=======`, `>>>>>>>`) в этих файлах, индексирует их через `git add -- <paths>`, проверяет отсутствие оставшихся unmerged-записей и выполняет `git commit --no-edit`.
  - **`--abort`:** проверяет наличие `MERGE_HEAD` и выполняет `git merge --abort`.
- **Узкое разрешение в `PolicyEngine`** (`internal/harness/policy.go`, `internal/harness/engine.go`):
  - В `ToolCheckInput` добавляются поля `InMergeConflict bool` и `MergeConflictPaths map[string]struct{}` (относительные пути со слэшами `/`).
  - В `Engine.handlePreTool` эти поля заполняются ТОЛЬКО если:
    1. Ветка worktree не `main` и не `master` (`branch != "" && branch != "main" && branch != "master"`).
    2. Фаза сессии не `review` (`sess.Phase != contracts.PhaseReview`).
    3. В gitdir worktree существует файл `MERGE_HEAD` (быстрая проверка `os.Stat` <0.1 ms, без запуска `git`, когда `MERGE_HEAD` нет).
    4. Только при наличии `MERGE_HEAD` вызывается `git diff --name-only --diff-filter=U` (с коротким таймаутом) для получения точного списка unmerged-путей.
  - В `PolicyEngine.Evaluate`: если `in.InMergeConflict` и `isWrite` и `relPath` входит в `in.MergeConflictPaths` (после проверки `resolveInsideWorktree` и `!isSensitiveFile`), правила `spec-only-spec-paths` и `implement-freeze-approved-specs` пропускаются для этого конкретного конфликтующего файла. Любые файлы вне `MergeConflictPaths` и любая запись на `main`/`master` или в `phase=review` остаются строго заблокированными.

### 4. Семантический 3-way merge для `openspec/specs/<capability>/spec.md` (`internal/openspec/merge.go`, `internal/ctxclient/agent_ops.go`, `internal/ctxclient/merge_sync.go`)

**Решение:**
- В `internal/openspec/merge.go` добавляется функция:
  `MergeBaselineSpec3Way(base, ours, theirs, capName string) (MergeSpecResult, error)`
  где `MergeSpecResult` содержит `Merged string`, `Clean bool`, `Conflicts []string` (список конфликтующих разделов/заголовков `### Requirement:`), `AddedFromOurs []string`, `AddedFromTheirs []string`.
- Алгоритм:
  1. Парсинг `base`, `ours`, `theirs` с помощью переиспользуемого парсера `applySpecSections` в `(heading, preamble, []reqBlock)` с ключом `normalizeReqKey(title)`.
  2. 3-way слияние `heading` и `preamble`: если обе стороны изменили одинаково или изменила только одна сторона -- принимается изменение; если обе изменили по-разному -- фиксируется конфликт (fail-closed).
  3. 3-way слияние требований по `reqBlock.Key`:
     - Есть в `base`:
       - без изменений у обеих -> `base`;
       - изменено только в `ours` -> `ours`;
       - изменено только в `theirs` -> `theirs`;
       - одинаковое изменение у обеих -> `ours`;
       - удалено одной стороной и не менялось другой -> удалить;
       - удалено обеими -> удалить;
       - изменено по-разному обеими ИЛИ изменено одной и удалено другой -> конфликт по заголовку требования (fail-closed).
     - Нет в `base`, добавлено только в `ours` -> `ours`.
     - Нет в `base`, добавлено только в `theirs` -> `theirs`.
     - Нет в `base`, добавлено обеими:
       - идентичные тела -> оставить один экземпляр;
       - разные тела -> конфликт по заголовку требования (fail-closed).
  4. Детерминированный порядок: сначала уцелевшие и добавленные требования в порядке `ours`, затем добавленные только в `theirs` в их порядке из `theirs`.
  5. Перед возвратом `Clean=true` запускается `ValidateSpecMarkdown("openspec/specs/"+capName+"/spec.md", merged, false)`; при наличии ошибок валидации возвращается `Clean=false` (fail-closed).
- Интеграция в `FinishChange` (`internal/ctxclient/agent_ops.go`, внутри `AcquireRepoMergeLock`):
  - Если `GitMergeTreeCheckRefs` вернул `!mtRes.Clean`, проверяется, что `len(mtRes.ConflictFiles) > 0` и КАЖДЫЙ путь соответствует `openspec/specs/<cap>/spec.md`.
  - Если да: вычисляется `mergeBase` (`git merge-base <mainBranch> <branch>`), читаются `base`/`ours`/`theirs` через `git show`, выполняется `openspec.MergeBaselineSpec3Way` для каждого файла.
  - При `Clean=false` хотя бы для одного файла `mainRoot` вообще не трогается, возвращается ошибка с указанием конфликтующих требований.
  - При `Clean=true` для всех файлов выполняется `git merge --no-commit --no-ff <branch>` в `mainRoot`, записываются объединенные файлы, индексируются `git add -- <paths>`, проверяется отсутствие оставшихся unmerged-файлов и выполняется `git commit --no-edit`. При любом сбое на этом пути немедленно выполняется `git merge --abort`, гарантируя чистоту `mainRoot`.

## Code Map

- `internal/harness/policy.go` -- классификатор `isReadOnlyTool`, `isReadOnlyShellCommand`, `isReadOnlyAuditExemptCall`, а также поля `InMergeConflict`/`MergeConflictPaths` в `ToolCheckInput` и учет конфликтующих путей в `PolicyEngine.Evaluate`.
- `internal/harness/engine.go` -- пропуск создания `PendingActionMarker` для read-only вызовов (с сохранением `EnqueueEvent`), автозахват локального lease на мутирующем `PreToolUse` при отсутствии владельца, детекция `MERGE_HEAD` и списка unmerged-путей в `handlePreTool` строго для не-`main` worktree.
- `internal/harness/leases.go` -- вспомогательная проверка gitdir/MERGE_HEAD рядом с `readGitBranchFast` (без лишних подпроцессов в обычном режиме).
- `cmd/ctx/agent_lease.go` -- устранение генерации `cli-<hex>` в `AgentLeaseTakeoverCmd.Run`, чтение env-переменных агентских сессий и claim-ready release/очистка локального владельца при отсутствии явного `session_id`.
- `internal/openspec/merge.go` -- новая реализация `MergeBaselineSpec3Way` и вспомогательного парсера структур спецификации на базе `applySpecSections`.
- `internal/ctxclient/merge_sync.go` -- новая реализация `MergeSyncWorktree` (`ctx agent merge-sync`) с поддержкой `--base`, `--continue`, `--abort` и семантического автослияния `openspec/specs/*/spec.md`.
- `internal/ctxclient/agent_ops.go` -- интеграция семантического 3-way merge `openspec/specs/*/spec.md` в критическую секцию `--merge` функции `FinishChange` и рекомендация `ctx agent merge-sync` при конфликтах кода.
- `cmd/ctx/agent_cmd.go` -- регистрация подкоманды `MergeSync AgentMergeSyncCmd` в `AgentCmd`.
- `internal/harness/harness_test.go`, `internal/harness/leases_test.go`, `cmd/ctx/agent_lease_test.go`, `internal/openspec/openspec_test.go`, `internal/ctxclient/agent_ops_test.go` -- автоматизированные тесты всех сценариев.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->
- 2026-12-08 (Blind Hunter + Edge Case Hunter): `intent_gap=0, bad_spec=0, patch=5 (high=3, medium=2), defer=1 (low=1: перестановка неканонических H2 в applySpecSections), reject=0`.
  - Addressed: (1) fail-closed отклонение ANSI-C quoting `$'...'`, запрет `VAR=val` префиксов, удаление `sed` и `git merge-tree` из read-only allowlist, запрет `-o`/`--output` в `sort`/`git`/`docker compose config` и `--pre`/`--pre-glob` в `rg`, согласование `isMutatingToolCall` через `stripSafeShellRedirects`; (2) `LeaseReleasedAt` + `LastDiskOwnerSig` для надежного сброса stale `LastHookSessionID` без воскрешения с диска, очистка локального владельца в `HandleRemoteLeaseEvent("takeover")`, атомарный `CheckAndClaimWorktreeLease` под одним `e.mu.Lock()`; (3) нормализация `--dir` через `git rev-parse --show-toplevel` и проверка staged-файлов на маркеры конфликта в `merge-sync --continue`; (4) fail-closed конфликт delete-vs-modify/add в `openspec.MergeBaselineSpec3Way`; (5) автоматические тесты на все граничные случаи.

## Verification Strategy

- Unit-тесты в `internal/harness/`:
  - Read-only инструменты (`read_file` внутри worktree и разрешенный MCP-метафайл вне worktree) и read-only shell (`docker ps`, `git status`, `grep`) НЕ создают `PendingActionMarker` на диске, записывают события в `AuditSpool` и при отсутствии `PostToolUse` не блокируют сессию после рестарта `AuditSpool`.
  - Мутирующие и неклассифицированные вызовы (`edit_file`, `rm`, `git commit`, `go test`, `docker ps > out.txt`, `echo $(whoami)`) по-прежнему создают `PendingActionMarker` и fail-closed блокируют сессию при неразрешенном маркере.
  - `PolicyEngine` по-прежнему блокирует чтение `.env`/ключей и выход за границы worktree для `read_file` и shell.
  - `MERGE_HEAD` в `feat/*` разрешает `edit_file` строго для unmerged-файлов даже в `phase=spec` и `phase=implement` (`openspec/specs/`), но блокирует неконфликтующие файлы, любую запись в `phase=review` и любую запись в `main`.
  - Автозахват локального lease на `PreToolUse` после claim-ready takeover без самоблокировки, с защитой от второго параллельного агента.
- Unit-тесты в `cmd/ctx/`:
  - `ctx agent lease takeover` без `--session-id`/`SDD_SESSION_ID` НЕ генерирует `cli-*`, освобождает удаленный lease (`POST /api/v1/leases/release`) и очищает `.ctx/session.json`; с `--session-id` или `SDD_SESSION_ID`/`AGY_CONVERSATION_ID` передает lease на этот реальный ID; при `403` от `control-plane` завершается ошибкой без очистки `.ctx/session.json`.
- Unit-тесты в `internal/openspec/`:
  - `MergeBaselineSpec3Way`: независимые `ADDED` требования из двух веток объединяются без конфликта; модификация разных требований объединяется; одинаковое добавление дедуплицируется; конфликтующие правки одного и того же `### Requirement:` или правка vs удаление возвращают `Clean=false` с точным именем требования.
- Интеграционные git-тесты в `internal/ctxclient/`:
  - `FinishChange --merge` автоматически сливает две параллельные ветки, добавившие разные `### Requirement:` в один `openspec/specs/<cap>/spec.md`, и fail-closed останавливается (оставляя `main` чистым), если обе ветки по-разному изменили один и тот же `### Requirement:`.
  - `MergeSyncWorktree` (`ctx agent merge-sync`) отказывает в `main`, чисто сливает `main` в `feat/*`, авторазрешает независимые spec-конфликты, останавливается на реальном конфликте кода, отклоняет `--continue` при оставшихся маркерах `<<<<<<<`, успешно завершает `--continue` после исправления и откатывает `--abort`.
- Полная проверка: `go vet ./...`, `go test -race ./internal/harness/... ./internal/openspec/... ./internal/ctxclient/... ./cmd/ctx/...`, `./bin/ctx agent spec validate --dir .`.

# Design: Волна 3 -- Уровни гейтов L0-L3, Human Co-Editing Loop и структурированные замечания (`tiered-gates-and-human-coediting`)

## Архитектура и решения

### 1. Схема БД и хранилище (`internal/store/`)

- **Timestamp-миграция:** `internal/store/migrations/20261207200000_tiered_gates_and_annotations.sql` (`-- +goose Up` и `-- +goose Down`) + синхронное обновление `internal/store/schema/schema.sql`:
  - `ALTER TABLE action_pages ADD COLUMN IF NOT EXISTS gate_level TEXT NOT NULL DEFAULT 'L2' CHECK (gate_level IN ('L1', 'L2', 'L3'))`
  - `ALTER TABLE action_pages ADD COLUMN IF NOT EXISTS annotations_json JSONB NOT NULL DEFAULT '[]'::jsonb`
  - `CREATE INDEX IF NOT EXISTS idx_action_pages_gate_status ON action_pages (gate_level, status, created_at DESC)`
  - `ALTER TABLE task_messages DROP CONSTRAINT IF EXISTS task_messages_kind_check; ALTER TABLE task_messages ADD CONSTRAINT task_messages_kind_check CHECK (kind IN ('question', 'reply', 'handoff', 'decision_note', 'status_note'))`
  - В `-- +goose Down`: откатить индекс, колонки `action_pages` и CHECK-ограничение `task_messages` (предварительно удалив/нормализовав строки `status_note`, если они есть, или `DELETE FROM task_messages WHERE kind = 'status_note'` перед восстановлением CHECK).
- **Модели (`internal/store/action_pages.go`, `task_mail.go`, `workflow.go`):**
  - Константы `GateLevelL0 = "L0"`, `GateLevelL1 = "L1"`, `GateLevelL2 = "L2"`, `GateLevelL3 = "L3"`.
  - `ReviewAnnotation`:
    ```go
    type ReviewAnnotation struct {
        FilePath       string `json:"file_path,omitempty"`
        LineRange      string `json:"line_range,omitempty"`
        RequirementRef string `json:"requirement_ref,omitempty"`
        Comment        string `json:"comment"`
    }
    ```
  - Валидация `NormalizeReviewAnnotations(in []ReviewAnnotation) ([]ReviewAnnotation, error)`: максимум 50 замечаний; `Comment` обязателен (<= 1000 рун); `FilePath` (если задан, <= 240 символов) не должен начинаться с `/`, содержать `..`, `\` или управляющие символы; `LineRange` (<= 32 символа, `^[0-9]+(-[0-9]+)?$`); `RequirementRef` (<= 64 символа).
  - `ActionPage.GateLevel` по умолчанию `"L2"` в `Normalize()`; в `ComputeContentSHA256()` значение `"L2"` (и пустое) опускается из канонического снимка для обратной совместимости SHA-256 существующих страниц, а `"L1"` и `"L3"` включаются в хэш.
  - `ActionPageResponse.Annotations []ReviewAnnotation`: сохраняется в `response_json` и дублируется в `annotations_json` в `RecordActionPageResponseTx` (`PGStore`) и в `MemoryStore` (с глубоким копированием в `cloneActionPage`).
  - `ActionPageFilter.GateLevel`: фильтрация по `gate_level` в `PGStore` и `MemoryStore`.
  - `TaskMessageKindStatusNote = "status_note"` добавляется в `TaskMessage.Validate()`.
  - `WorkflowEvent.Annotations` и `WorkflowCommand.Annotations`: копируются в `Workflow.apply()` и сохраняются в `task_workflows.record` JSONB (без изменения таблицы `task_workflows`).

### 2. API и Go SSR UI (`internal/api/`)

- **Создание и список страниц (`internal/api/action_pages.go`):**
  - `POST /api/v1/pages` принимает `gate_level` (`L1|L2|L3`, по умолчанию `L2`); `GET /api/v1/pages` поддерживает `?gate_level=L1|L2|L3`.
  - `openProposalDecisionPage` и `openSpecDecisionPage` явно устанавливают `GateLevel: store.GateLevelL2`.
- **Ответ на страницу (`POST /p/{id}/respond`):**
  - Принимает `annotations` в JSON (`annotations: [...]`) и в HTML-форме (через JSON-поле `annotations_json` или повторяемые поля `annotation_file_path`, `annotation_line_range`, `annotation_requirement_ref`, `annotation_comment`).
  - Все тексты аннотаций (`file_path`, `line_range`, `requirement_ref`, `comment`) проходят fail-closed `scanTextClean(deps.Scanner, ...)` и `store.NormalizeReviewAnnotations`.
  - Для `gate_level == "L3"`: требуется явное подтверждение (`confirm_l3 == "true"` / `"on"` в HTML-форме или `confirm_l3: true` в JSON; если не передано -- `422 Unprocessable Entity`), и 1-клик ответ из `/inbox` для `L3` не рендерится.
  - Для быстрого 1-клик ответа `L1` из `/inbox`: поддерживается валидированный `return_to` (строго `/inbox` или `/inbox?...` без схемы/хоста/переносов строк) для редиректа `303 See Other` обратно во входящие после успешного ответа.
  - В SSE-событии `action_page.responded` передаются только метаданные (`gate_level`, `annotations_count`), без сырого текста замечаний.
- **Workflow Decisions (`/r/{id}` и `/api/v1/tasks/{id}/workflow/decision{,/confirm}`):**
  - `ApplyDecisionInput` и `ChatConfirmationInput` принимают опциональный массив `annotations[]`, который валидируется, сканируется fail-closed `deps.Scanner` и сохраняется в `WorkflowEvent.Annotations`.
  - `templates/review_page.html` и `internal/api/review_page.go`: при `CanSign == true` показывают компактный блок добавления замечаний (отправляются в теле `fetch`), а в закрытой квитанции отображают сохраненные `Annotations`.
- **Почта и приоритизированный `/inbox` (`internal/api/task_mail.go`, `inbox_page.go`, `page_templates.go`, `templates/inbox.html`, `action_page.html`, `thread.html`, `styles.css`):**
  - `POST /api/v1/tasks/{id}/messages` поддерживает `kind = "status_note"` (L0 FYI). `status_note` НЕ генерирует пробуждающее SSE-событие `task_message.posted` и не засоряет `scope=mine` (виден в `scope=all`, `?gate=L0` и в треде `/t/{id}`).
  - `GET /api/v1/inbox` и `GET /inbox` поддерживают `?gate=L3|L2|L1|L0`.
  - Сортировка `buildUnifiedInbox`:
    1. Сначала открытые/активные элементы (`open`/`pending`/`active`), затем завершенные (`answered`/`closed`/`approved`/`rejected`).
    2. Внутри открытых элементов -- приоритет гейта: `L3` (ранг 3) -> `L2` (ранг 2) -> `L1` (ранг 1) -> `L0`/прочее (ранг 0).
    3. При равном приоритете -- `UpdatedAt DESC`, затем `ID DESC`.
  - Бейджи на русском: `L3 · Эскалация` (красный/danger акцент), `L2 · Чекпоинт`, `L1 · Уточнение`, `L0 · Инфо`.
  - В `templates/inbox.html` для открытых `action_page` с `gate_level == "L1"` и `mode == "single"` (при наличии cookie-сессии, CSRF и прав ответа) рендерятся встроенные кнопки 1-клик ответа (`POST /p/{id}/respond` с `_csrf`, `page_sha256`, `return_to`).
  - В `templates/action_page.html` и `templates/thread.html` отображаются бейдж уровня гейта, редактор `annotations[]` (на открытой `/p/{id}`), и список сохраненных замечаний в ответе и на карточке страницы в `/t/{id}`.

### 3. Human Co-Editing Loop и локальный радар `main` в `harnessd` (`internal/harness/`)

- В `SessionBinding` добавляются in-memory (`json:"-"`) поля:
  - `AgentWrittenHashes map[string]string` (нормализованный `relPath -> sha256` из `PostToolUse`)
  - `ObservedFileHashes map[string]string` (последний наблюденный `relPath -> sha256` на `SessionStart`/`BeforeTurn`/`PostToolUse`)
  - `LastKnownMainSHA string` (последний наблюденный SHA ветки `main`/`master` для локального L0-уведомления)
- Новый файл `internal/harness/coedit.go`:
  - `recordAgentWriteLocked(sess, relPath, sha256)`: вызывается из `handlePostTool` после успешного `CaptureFileEvidence`.
  - `detectHumanEdits(ctx, sess)`: вызывает `InspectGit(ctx, sess.WorktreeRoot)` с коротким таймаутом (<= 500ms), парсит `StatusText` (игнорируя `.ctx/`, `.context/`, `.worktrees/`, `.pi-go/`, `.codex/`, `.agents/hooks.json`, `.agents/mcp_config.json`, до 64 файлов), вычисляет SHA-256 через `CaptureFileEvidence` (`O_NOFOLLOW`, лимит 32 MiB; удаленный файл -> `"DELETED"`).
  - Файл классифицируется как ручная правка человека, если:
    - он был записан агентом (`agentHash, ok := AgentWrittenHashes[p]`), но `liveHash != agentHash` и `liveHash != ObservedFileHashes[p]`; ИЛИ
    - он не записывался агентом (`!ok`), и `prev, seen := ObservedFileHashes[p]; !seen || prev != liveHash`.
  - После формирования списка `humanFiles` обновляется `ObservedFileHashes` (включая очистку файлов, вернувшихся в чистое состояние), так что повторный `BeforeTurn` без новых правок человека НЕ повторяет уведомление.
  - В `InjectContext` (отдельно от `LOCAL SPEC CHANGED` и `SPEC DRIFT`) добавляется строка:
    `HUMAN EDITS DETECTED: <files> -- прочитайте эти файлы и сохраните ручные правки пользователя; не перезаписывайте их и не трактуйте как дрейф.`
  - `detectMainBranchAdvance(sess)`: быстрое чтение ref ветки `main`/`master` из `.git` (без подпроцессов, <0.2ms). Для feature-worktree (где текущая ветка != `main`/`master`), если `LastKnownMainSHA` уже был известен и изменился, инжектирует неблокирующее `L0` уведомление `L0 MAIN ADVANCED: main updated (<old> -> <new>); проверьте конфликты через ctx agent brief --dir .`.

### 4. CLI и пост-мердж рассылка `L0` (`internal/ctxclient/`, `cmd/ctx/`)

- `internal/ctxclient/agent_ops.go` (`FinishChange`):
  - После успешного `merge` в `main`/`master` и получения нового `mergedHeadSHA` выполняется best-effort уведомление всех активных соседних worktree (кроме `mainRoot` и только что слитой ветки):
    - для каждого соседа с `Session.TaskID != ""` запускается read-only `GitMergeTreeCheckRefs(ctx, mainRoot, mainBranch, sibling.Branch)`;
    - если `client != nil`, отправляется `POST /api/v1/tasks/{siblingTaskID}/messages` с `kind: "status_note"`, `idempotency_key: "main-advance/" + shortSHA(mergedHeadSHA) + "/" + sibling.Branch` и кратким текстом о продвижении `main` (с перечнем конфликтующих файлов, если они обнаружены). Ошибки сети не прерывают `finish` (fail-open).
- `cmd/ctx/agent_page.go`:
  - `ctx agent page create --gate L1|L2|L3` (по умолчанию `L2`), `ctx agent page list --gate L1|L2|L3`.
  - `ctx agent page get` и `ctx agent page wait` возвращают полный `store.ActionPage`, автоматически включая `gate_level` и `response.annotations`.
- `cmd/ctx/agent_mail.go`:
  - Расширить `AgentMailSendCmd.Kind` на `question,handoff,reply,status_note`, добавить алиас `post` (`aliases:"post"`), чтобы работали и `ctx agent mail post --kind status_note`, и `ctx agent mail send --kind status_note`.
  - Добавить `--gate L0|L1|L2|L3` в `ctx agent mail inbox`.

## План тестирования

- `ctx agent check --dir <wt>` (`go vet ./...`, `go test -race ./...`).
- `go build ./...` и проверка stdlib-only инварианта `cmd/harness-hook`.
- Новые и расширенные автотесты:
  - `internal/store/tiered_gates_test.go` и `internal/store/tiered_gates_pg_test.go`: миграция `20261207200000` (Up + Down + повторный Up), `gate_level` default/filter/SHA-compat, `annotations[]` валидация и паритет `PGStore`/`MemoryStore`, `task_messages.kind = 'status_note'`, `WorkflowEvent.Annotations`.
  - `internal/api/tiered_gates_test.go`:
    - `POST /api/v1/pages` с `L1`/`L2`/`L3` и `GET /api/v1/pages?gate_level=...`;
    - приоритизация `/inbox` (`L3 -> L2 -> L1 -> L0`), фильтр `?gate=`, 1-клик ответ для `L1` с CSRF + `return_to`, обязательное подтверждение `L3` (отказ `422` без `confirm_l3`, успех с `confirm_l3`), `status_note` не будит агентов и не попадает в `scope=mine`;
    - структурированные `annotations[]` на `POST /p/{id}/respond` (JSON + HTML), `POST /api/v1/tasks/{id}/workflow/decision` и `/workflow/decision/confirm`, fail-closed блокировка секретов/PII и `../`/абсолютных путей в `file_path`, отображение аннотаций на `/p/{id}`, `/r/{id}`, `/t/{id}`.
  - `internal/harness/coedit_test.go`:
    - `PostToolUse` записывает хэш файла агента -> следующий `BeforeTurn` молчит (нет ложного срабатывания);
    - ручная правка человека того же файла -> `BeforeTurn` инжектирует `HUMAN EDITS DETECTED: <file>` (и НЕ дублирует на следующем ходе без новых правок);
    - ручная правка нового файла -> `HUMAN EDITS DETECTED`;
    - локальный `L0 MAIN ADVANCED` при продвижении `main` для соседнего feature-worktree.
  - `internal/ctxclient/finish_main_advance_test.go` и `cmd/ctx/tiered_gates_cli_test.go`:
    - `FinishChange --merge` отправляет `L0 status_note` соседнему worktree (с указанием конфликтующего файла при конфликте);
    - `ctx agent page create --gate L1|L3`, `ctx agent mail post --kind status_note`, `ctx agent mail inbox --gate L3`, `ctx agent page get` с `annotations[]`.
- `ctx agent spec validate --dir <wt> --change tiered-gates-and-human-coediting`.

## Review Triage Log (Double Adversarial Review)

По итогам двойного adversarial-ревью (`Blind Hunter` + `Edge Case Hunter`) подтверждены и исправлены все P0/P1 и значимые P2 находки:

- **[P0, исправлено] Криптографическая целостность `annotations[]` для Ed25519 решений (`/workflow/decision` и `/workflow/decision/confirm`)**: добавлен канонический хэш `store.HashReviewAnnotations` и домен подписи `v2` (`sdd-harness/chat-confirmation/v2\n<taskID>\n<snapshot>\n<annSHA256>` и `sdd-harness/workflow-decision/v2\n<proposalID>\n<bodyText>\n<annSHA256>`), когда `len(annotations) > 0`; неподписанные аннотации на `v1`-подписи отклоняются с `403 Forbidden`, а повтор с другими аннотациями возвращает `409 Conflict`. В `updateWorkflow` нормализация `c.Annotations` выполняется до вычисления `digest(c)` (равенство `WorkflowReceipt.Digest == WorkflowEvent.DecisionDigest`). В `review_page.html` JS вычисляет SHA-256 и подписывает `v2`.
- **[P0, исправлено] Новое `L0 status_note` больше не скрывает неотвеченные вопросы в `/inbox` и работает `?gate=L0` на дефолтном `scope=mine`**: в `buildUnifiedInbox` `nonStatusLatest` и `repliedParents` игнорируют `status_note`/`decision_note`, поиск `q` не протаскивает `status_note` в `mine`/`waiting`, а явный `?gate=L0` возвращает `L0` даже при `scope=mine`. В `inbox_page.go` вкладки `"Для меня"` / `"Жду ответа"` сбрасывают `gate=L0`.
- **[P0/P1, исправлено] Детекция удалений файлов, лимит 64 после фильтра игнорируемых каталогов, защита от FIFO и TOCTOU в `harnessd`**: в `coedit.go` заменено `os.IsNotExist` на `errors.Is(evErr, os.ErrNotExist)`; `isIgnoredHarnessRelPath` применяется внутри `parsePorcelainZPaths` до отсечки 64 и при усечении не вытесняет `ObservedFileHashes`/`AgentWrittenHashes`; добавлены `WriteSeq`/`AgentWriteSeqs` против TOCTOU-гонки с `PostToolUse`; в `evidence.go` добавлена предпроверка `os.Lstat` + `O_NONBLOCK`; `SessionStart` тихо фиксирует baseline, а `PostToolUse` покрывает `delete_file`, `apply_patch` и мутирующие shell-команды.
- **[P1, исправлено] `status_note` исключен из часовой квоты агента и из пробуждения `ctx agent mail wait`**: в `PGStore`/`MemoryStore` `kind=status_note` не расходует `DefaultAgentMailHourlyQuota` (20/час); в `findReply` `status_note` пропускается; в `main_advance.go` `idempotency_key` использует SHA-256 `(taskID, branch)` без коллизий на длинных ветках.
- **[P2, исправлено] `AllowComment == false`, расширенная санитизация `file_path`, порядок CSRF и рендер `line_range`**: при `AllowComment=false` аннотации отклоняются (`422`) и блок редактора скрывается; `NormalizeReviewAnnotations` запрещает `:`, `~` и любые управляющие руны (`unicode.IsControl`); разбор `annotations_json` перенесен после CSRF-проверки; `line_range` отображается в HTML даже без `file_path`; CLI нормализует регистр `gate_level` из `--input-file`.
- **[Тесты, закрыты все пробелы]**: добавлены end-to-end тест `FinishChange --merge` (с длинными ветками и fail-open 500), тесты Ed25519 `v2`/`v1` (403/409/422), HTML `annotation_*`, `AllowComment=false`, `status_note` + вопрос в `scope=mine`, освобождение квоты, удаление файлов, 70 файлов в `.ctx/`, `delete_file`/`touch`, revert & re-edit, и CLI `--input-file` / `page list --gate` / `mail send`.

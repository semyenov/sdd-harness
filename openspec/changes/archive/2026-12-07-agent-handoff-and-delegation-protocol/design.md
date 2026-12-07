# Design: Волна 4 -- Протокол передачи задач, делегирования агентов и готовность к параллельным волнам

## 1. Архитектурный обзор

Волна 4 замыкает четырехволновую модель взаимодействия людей и агентов в `sdd-harness`:
- **Волна 1** разделила субъект (`Actor`) и исполнителя (`Executor`).
- **Волна 2** ввела атомарные `agent_leases` и Live Presence.
- **Волна 3** добавила уровни гейтов `L0-L3`, Human Co-Editing Loop и криптографически подписанные `annotations[]`.
- **Волна 4** формализует управление владельцами возможностей (`MAINTAINERS`), передачу ответственности (`task_handoffs`), контролируемое меж-агентное консультирование (`consult`), черновики ответов с человеческой подписью (`draft_answer` -> `L2 signoff`), а также безопасный параллельный запуск и слияние до 4 независимых волн (`owned_paths`/`depends_on` DAG + `<git-common-dir>/sdd-merge.lock`).

Все компоненты реализованы на чистом Go (`go 1.26+`), `huma/v2`, PostgreSQL 17 (`pgx/v5`, `goose/v3`), нативном `git` и Go SSR HTML. `cmd/harness-hook` не затрагивается и сохраняет инвариант stdlib-only.

## 2. Схема данных и миграция (`20261207210000_handoff_and_delegation.sql`)

### 2.1 Таблица `task_handoffs`
```sql
CREATE TABLE IF NOT EXISTS task_handoffs (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    task_id            UUID NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    from_actor_id      TEXT NOT NULL REFERENCES actors(id),
    from_executor_kind TEXT NOT NULL DEFAULT 'human' CHECK (from_executor_kind IN ('human', 'agent')),
    from_agent_kind    TEXT NOT NULL DEFAULT '',
    from_session_id    TEXT NOT NULL DEFAULT '',
    to_actor_id        TEXT NOT NULL REFERENCES actors(id),
    capability         TEXT NOT NULL DEFAULT '',
    worktree_key       TEXT NOT NULL DEFAULT '',
    transfer_lease     BOOLEAN NOT NULL DEFAULT FALSE,
    status             TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'accepted', 'completed', 'declined')),
    summary            TEXT NOT NULL,
    context_refs       JSONB NOT NULL DEFAULT '[]'::jsonb,
    resolution_note    TEXT NOT NULL DEFAULT '',
    accepted_by        TEXT REFERENCES actors(id),
    accepted_at        TIMESTAMPTZ,
    resolved_by        TEXT REFERENCES actors(id),
    resolved_at        TIMESTAMPTZ,
    message_id         UUID REFERENCES task_messages(id) ON DELETE SET NULL,
    idempotency_key    TEXT NOT NULL DEFAULT '',
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
```
Индексы:
- `idx_task_handoffs_task_status ON task_handoffs(task_id, status, created_at DESC)`
- `idx_task_handoffs_to_status ON task_handoffs(to_actor_id, status, created_at DESC)`
- `idx_task_handoffs_idempotency ON task_handoffs(task_id, idempotency_key) WHERE idempotency_key <> ''` (UNIQUE)

### 2.2 Расширение `task_messages`
- Обновляется `task_messages_kind_check`: `IN ('question','reply','handoff','decision_note','status_note','consult','draft_answer')`.
- Добавляются колонки:
  - `hop_count INTEGER NOT NULL DEFAULT 0 CHECK (hop_count >= 0 AND hop_count <= 2)`
  - `delegation_root_id UUID REFERENCES task_messages(id) ON DELETE SET NULL`
  - `action_page_id UUID REFERENCES action_pages(id) ON DELETE SET NULL`
- Индекс `idx_task_messages_delegation_root ON task_messages(delegation_root_id, created_at ASC) WHERE delegation_root_id IS NOT NULL`.
- Down-миграция обратимо удаляет `task_handoffs`, индекс и новые колонки `task_messages`, нормализуя/удаляя `consult`/`draft_answer` перед возвратом constraint к состоянию Волны 3.

### 2.3 Паритет `PGStore` и `MemoryStore`
В `store.Repository` добавляются:
- `DeleteCapabilityMaintainer(ctx context.Context, capability string) (bool, error)`
- `CreateTaskHandoff(ctx context.Context, h TaskHandoff) (TaskHandoff, error)`
- `GetTaskHandoff(ctx context.Context, id string) (TaskHandoff, error)`
- `ListTaskHandoffs(ctx context.Context, filter TaskHandoffFilter) ([]TaskHandoff, error)`
- `AcceptTaskHandoff(ctx context.Context, input AcceptTaskHandoffInput) (AcceptTaskHandoffResult, error)`
- `CompleteTaskHandoff(ctx context.Context, id, actorID, note string) (TaskHandoff, error)`
- `DeclineTaskHandoff(ctx context.Context, id, actorID, note string) (TaskHandoff, error)`

Атомарность `AcceptTaskHandoff`:
- В `PGStore` выполняется в одной транзакции с `SELECT ... FROM task_handoffs WHERE id = $1 FOR UPDATE`.
- Проверяется `status == "open"` (иначе `ErrHandoffInvalidTransition`).
- Обновляется `task_handoffs` (`status='accepted'`, `accepted_by`, `accepted_at`, `resolution_note`).
- Обновляется `tasks` (`assignee_actor_id = handoff.ToActorID`, `revision = revision + 1`, `updated_at = NOW()`).
- Если `handoff.TransferLease && handoff.WorktreeKey != ""`: проверяется строка `agent_leases` для `worktree_key` (`FOR UPDATE`). Если аренда принадлежит `handoff.FromActorID` или уже истекла (или принимающий -- администратор), то:
  - при непустом `input.SessionID` и `input.AgentKind` выполняется атомарный перевод `actor_id = handoff.ToActorID`, `agent_kind = input.AgentKind`, `session_id = input.SessionID`, `expires_at = NOW() + ttl`;
  - иначе аренда прежнего владельца освобождается (`DELETE`), чтобы принимающий или его агент мог немедленно взять worktree без ручного `takeover`.
  - Если аренда активно удерживается третьим несвязанным участником и принимающий не администратор -- аренда третьего лица НЕ трогается, а в результате возвращается `LeaseTransferSkipped = true` (без несанкционированного захвата чужого worktree).

## 3. Протоколы безопасности и границ полномочий

### 3.1 `MAINTAINERS` (только человек-администратор на мутации)
- `GET /api/v1/maintainers` и `GET /api/v1/maintainers/resolve` -- read-only для всех аутентифицированных субъектов и агентов.
- `PUT /api/v1/maintainers/{capability}` и `DELETE /api/v1/maintainers/{capability}` -- требуют `actor.Role == contracts.RoleAdmin` И `requireHumanExecutor(ctx)` (агенты получают `403 Forbidden`).
- HTML-формы `POST /specs/maintainers` и `POST /specs/maintainers/delete` требуют `cookie`-сессию, валидный `csrf_token` и `actor.Role == contracts.RoleAdmin`.
- Все мутации записываются в `audit_events` (`maintainer_updated`, `maintainer_deleted`) с метаданными (`capability`, `reviewer_actor_id`, `actor_id`, без PII).

### 3.2 Ограниченный `consult`
- `MaxConsultHops = 2`, `DefaultAgentConsultHourlyQuota = 10`.
- Внутри транзакции `PostTaskMessage` при `kind == "consult"`:
  1. Запрещается самоконсультация (`recipient_actor_id == author_actor_id` и при этом `author_session == ""` или тот же актор без явного другого получателя -- для надежности `recipient_actor_id == author_actor_id` всегда блокируется для `consult`, так как меж-агентный/меж-командный `consult` адресован другому владельцу/специалисту).
  2. Если `parent_id != ""`: загружается родительское сообщение (должно принадлежать той же задаче). Если родитель имеет `kind == "consult"`, вычисляются `hop_count = parent.HopCount + 1` и `delegation_root_id = coalesce(parent.DelegationRootID, parent.ID)`. Если `hop_count > 2` -- `ErrConsultHopLimit` (`422`).
  3. Защита от циклов: проверяются все сообщения цепочки (`id = delegation_root_id OR delegation_root_id = rootID`). Если `recipient_actor_id` уже фигурировал как `author_actor_id` в этой цепочке -- `ErrConsultCycle` (`422`).
  4. Для `author_kind == "agent"` применяется сериализованная квота `10/час` на пару `(author_actor_id, recipient_actor_id)` по `kind = 'consult'` (плюс общая квота агентской почты `20/час`). Превышение возвращает `429 Too Many Requests`.
  5. `consult` не меняет `tasks.assignee_actor_id`, `agent_leases`, статусы спецификаций или решений.

### 3.3 `draft_answer` (Draft-then-Sign)
- При `POST /api/v1/tasks/{id}/messages` с `kind == "draft_answer"`:
  1. Определяется подписант: `recipient_actor_id` (если указан, активен и не `viewer`) либо `resolveMaintainerActor(ctx, capability, taskID)`. Если подписант не найден -- `422`.
  2. Fail-closed проверка секретов/PII выполняется до записи сообщения и страницы.
  3. Создается `task_messages` (`kind='draft_answer'`, `recipient_actor_id=signer`) и связанный `L2` ActionPage (`kind='signoff'`, `gate_level='L2'`, `recipient_actor_id=signer`, `parent_message_id=msg.ID`, `mode='single'`, варианты `A`/`E`/`R`, `allow_comment=true`).
  4. Поле `task_messages.action_page_id` связывается с созданной страницей.
  5. Агент получает в ответе `action_page_id` и `action_page_url` и не может ответить на эту страницу (Волна 1 `requireHumanExecutor` -> `403`).
  6. В `/inbox` мейнтейнера страница отображается на уровне `L2` с пометкой черновика ответа; после клика человека в браузере фиксируется подписанный ответ и пробуждается ожидающий агент.

### 3.4 SSE и `harnessd`
- Новое SSE-событие `task_handoff_updated` содержит только метаданные (`handoff_id`, `task_id`, `status`, `from_actor_id`, `to_actor_id`, `worktree_key`, `transfer_lease`, `target_session_id`), без `summary` и `resolution_note`.
- `task_message_posted` эмитится для `question`, `handoff`, `consult`, `draft_answer` (только метаданные: `message_id`, `task_id`, `kind`, `recipient_actor_id`, `hop_count`, `action_page_id`).
- `recovery_cursor.go` в `harnessd` форматирует компактные безопасные уведомления (`HANDOFF`, `CONSULT (hop X/2)`, `DRAFT ANSWER (L2 signoff)`) и вызывает `dispatchWake` целевому участнику.

## 4. Готовность к 4 параллельным волнам

### 4.1 Парсер метаданных и DAG (`internal/openspec/wave_dag.go`)
- `ParseProposalWaveMetadata(markdown string) (WaveMetadata, bool, error)`:
  - Если `proposal.md` начинается с `---\n` (или `---\r\n`), выделяет блок YAML до закрывающего `---` и строго декодирует `wave`, `owned_paths`, `depends_on` (неизвестные ключи допустимы или игнорируются? Лучше `yaml.Unmarshal` в явную структуру с валидацией типов).
  - Если frontmatter отсутствует -- возвращает `hasMetadata=false, err=nil` (полная обратная совместимость со всеми существующими изменениями).
  - Проверяет каждый путь в `owned_paths`: не пустой, без ведущего `/`, без `~`, без `\`, без сегмента `..`, без управляющих символов.
  - Проверяет `depends_on`: валидный slug, без самоссылки.
- `AnalyzeActiveWaves(repoRoot string) (WavePlanReport, error)`:
  - Сканирует `openspec/changes/*` (кроме `archive`) и извлекает архивные slug из `openspec/changes/archive/YYYY-MM-DD-<slug>`.
  - Строит граф зависимостей активных волн и выполняет DFS-поиск циклов (`Cycles [][]string`).
  - Для каждой активной волны вычисляет `BlockedBy []string` (активные зависимости, которые еще не архивированы) и `MissingDependencies []string` (не найдены ни среди активных, ни среди архивных).
  - Вычисляет `PathOverlaps []WavePathOverlap` для каждой пары **независимых** активных волн (ни одна не зависит транзитивно от другой), чьи `owned_paths` пересекаются (точное совпадение, префикс каталога или `path.Match` glob).
  - `ValidateAllActive` возвращает ошибку при наличии циклов зависимостей (или невалидного frontmatter в любой активной волне).
  - `BuildBrief` включает `WavePlan` в `BriefReport`, а `ctx status` / `ctx brief` / `ctx agent brief` выводят сводку параллельных волн (готовые, заблокированные, пересечения `owned_paths`, циклы).

### 4.2 Сериализованная блокировка слияния (`internal/ctxclient/merge_lock.go`)
- Функция `resolveGitCommonDir(ctx, repoDir)` запускает `git rev-parse --git-common-dir` и приводит относительный путь к абсолютному относительно `repoDir`.
- `acquireRepoMergeLock(ctx, mainRoot, branch, timeout)` открывает `<common-dir>/sdd-merge.lock` (`O_CREATE|O_RDWR`, `0o600`) и берет эксклюзивный `syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB)` с экспоненциальным/фиксированным ожиданием (25--50ms) с уважением `ctx.Done()` и дефолтным таймаутом `30s`.
- После захвата записывает в файл диагностический JSON (`pid`, `branch`, `acquired_at`) для отладки без удаления файла при освобождении (исключает гонку unlink-lockfile в POSIX).
- В `FinishChange` (`internal/ctxclient/agent_ops.go`) блокировка берется непосредственно перед финальной проверкой `isGitAncestor` / чистоты `mainRoot` / `GitMergeTreeCheckRefs` / `git merge --no-edit` и снимается сразу после `git merge --no-edit` (в `defer` внутри выделенной helper-функции или явным вызовом до `notifySiblingsMainAdvanced` / `SyncSources`).
- Таким образом, если 4 волны завершаются в один момент, они выполняют `merge --no-edit` строго по очереди; вторая волна видит обновленный `HEAD` ветки `main`, честно проходит `GitMergeTreeCheckRefs` против нового `main` и либо чисто вливается, либо предсказуемо останавливается с точным списком конфликтующих файлов.

## 5. Review Triage Log

Двойное адверсарное ревью (`Blind Hunter Wave 4 Protocol` + `Edge Case Hunter Wave 4 Protocol`) и разбор скриншота верстки сайдбара `/p/{id}` выявили 11 подтвержденных замечаний -- все исправлены и покрыты регрессионными автотестами:

1. **[P1] Fail-open сканер и отсутствие лимита длины в `handleHandoffActionHTML` и переходах `task_handoffs`:** исправлено (`503` при `deps.Scanner == nil`, лимит `2000` рун в HTML-обработчике и методах `Accept/Complete/DeclineTaskHandoff`).
2. **[P1] Захват владения задачей сторонним участником или самопередача (`from_actor_id == to_actor_id`):** запрещен self-handoff в `TaskHandoff.Normalize()` и API (`422`), создание handoff ограничено участниками задачи (`assignee`, `created_by`, workflow `reviewer`/`assignee`, `admin`, иначе `403`).
3. **[P1] Обход `max_hops=2` и детекции циклов `consult` через промежуточное не-`consult` сообщение и неучтенных `recipient_actor_id` + порядок `IdempotencyKey` в `MemoryStore`:** реализован полный рекурсивный обход цепочки `parent_id` (`WITH RECURSIVE` в PG и цикл по предкам в Memory) с проверкой обоих полей `author_actor_id`/`recipient_actor_id`, проверка `IdempotencyKey` в `MemoryStore` перенесена до проверок `consult`.
4. **[P1] Коллизия `draft_answer` ActionPage с `idx_action_pages_open_dedup` и преждевременная эмиссия SSE:** исключен `kind = 'signoff'` из `idx_action_pages_open_dedup` (миграция `20261207210000`, `schema.sql`, `PGStore`, `MemoryStore`), проверяется `page.ParentMessageID == created.ID`, заполняются `Capability` и аудит `action_page.created`, а `EventTaskMessagePosted` с `action_page_id` эмитится после успешной привязки.
5. **[P1] Повреждение собственной аренды `to_actor_id` и skew чтения после `Commit` в `AcceptTaskHandoff`:** при пустом `SessionID` освобождается только *активная* аренда прежнего владельца (`from_actor_id` или чужая для `admin`, но не `to_actor_id`), перевод на сессию разрешен только при `actingActorID == h.ToActorID` с очисткой `waiting_page_id`/`conflict_summary` и обновлением `task_id`, чтение обновленных строк перенесено внутрь PG-транзакции (`RETURNING`).
6. **[P1] Сиротские сообщения, усечение `handoff:` ключа >120 символов и узкая проверка идемпотентности `CreateTaskHandoff`:** валидация и `CreateTaskHandoff` выполняются до `PostTaskMessage`, ключ сообщения ограничен `"handoff:" + created.ID` (44 символа) и связывается через `SetTaskHandoffMessageID`, индекс идемпотентности расширен до `(task_id, from_actor_id, idempotency_key)` со сравнением всех канонических полей.
7. **[P1] Дубликаты/призрачные элементы `handoff` и `draft_answer` в `/inbox`, пустой статус `handoff` и самопробуждение в `harnessd`:** в `buildUnifiedInbox` исключены служебные сообщения `handoff` и связанные `draft_answer` из тредовых кандидатов, добавлены русские статусы `handoff` в `/inbox`, добавлен `acting_actor_id` в `EventTaskHandoffUpdated` для исключения самопробуждения и ветка в `buildWakeSignal`.
8. **[P1/P2] Точность `wavePathsOverlap`, парсер YAML frontmatter и ошибки парсинга в `wave_dag.go`:** заменена грубая префиксная эвристика на посегментное DP-пересечение glob-шаблонов (`**`, `*`, `?`, `[...]`), добавлена поддержка UTF-8 BOM, комментариев `#`, `-\t` и неизвестных списков, проверка активных зависимостей выполняется до архивных, ошибки frontmatter отражаются в `WaveNodeReport.ParseError` (`Ready: false`).
9. **[P1/P2] Гонка префлайта `FinishChange --merge` и `EINTR` в `merge_lock.go`:** проверка `mainRoot` в `preflightFinishMergeTarget` обернута в `AcquireRepoMergeLock`, добавлен повтор на `syscall.EINTR`.
10. **[P2] `X-Agent-Session`, валидация `capability` и CLI-валидация:** `resolveExecutorFromHeaders` трактует непустой `X-Agent-Session` как агентский исполнитель; введена валидация `IsValidCapabilityName` + fail-closed сканер на мутациях `MAINTAINERS` и `maxlength="128"` в `/specs`; в `ctx agent handoff` проверяются `--transfer-lease` без `--worktree`, непустой `--summary` и UUID `--task`.
11. **[UX BugFix по скриншоту] Горизонтальное обрезание боковой панели `.tg-aside` на `/p/{id}` (`styles.css` после слияния `web-ui-editorial-redesign`):** добавлены `grid-template-columns: minmax(0, 1fr)` и `overflow-x: hidden` на `.tg-aside`, `min-width: 0; max-width: 100%` на `.tg-aside-card`, `overflow-wrap: anywhere` на `.tg-toc a` и `.tg-body code`, перенос `.tg-sha-inline` и сброс `max-height`/`overflow` на узких экранах.

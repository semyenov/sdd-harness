# Design: Волна 1 -- целостность хранилища, сканера, harnessd и настоящий merge OpenSpec (`core-integrity-and-spec-merge`)

## Architecture

### 1. Хеширование `page_secret_hash` и персистентный `handoff_pinned` (`internal/store/`)
- `makePageToken(snapshotID, leaseToken, pageSecretHash string, offset int)`: вычисляет `HashBytes(snapshotID + "|" + leaseToken + "|" + pageSecretHash + "|" + strconv.Itoa(offset))`.
- В `CreateRecoverySnapshot` (`postgres_reliability.go`, `memory_reliability.go`):
  - `pageSecretHash := HashToken(randomSecretHex(24))` -- в БД в колонку `page_secret_hash` записывается только 64-символьный SHA-256 hex, никогда не сырой секрет.
  - Клиентский `leaseToken` никогда не хранится в БД в открытом виде (только `lease_token_hash`), поэтому знание read-only дампа БД не позволяет подделать `page_token`.
- В `ValidateRecoveryHandoff`:
  - Внутри транзакции с блокировкой `stream_state` выставляется `UPDATE recovery_leases SET handoff_pinned = TRUE WHERE snapshot_id = $1` (в `MemoryStore`: `snap.HandoffPinned = true`).
  - Счетчик активных пинов по `snapshot_id` (`s.pinRefCount[snapshotID]++`) гарантирует, что при завершении `releasePin()` флаг `handoff_pinned` сбрасывается в `FALSE` только когда последний локальный пин этого `snapshot_id` отпущен.

### 2. Fail-closed сканер, единый `proposals` -> `uri_ownership`, `UpsertSpec` и овервью реконсилятора
- `internal/mcp/server.go` (`sdd_propose_note`):
  - Если `scanner == nil` -> отказ fail-closed.
  - Сканируется `in.Title` и `in.Body` через `scanner.SanitizeForIngestion`; любая находка секрета отклоняет предложение.
- `internal/api/server.go`:
  - В `POST /api/v1/sources/sync` при `RepublishOpenViking == true`: если `deps.Scanner == nil` -> `503 Service Unavailable`; для каждого материала вызывается `sanitized, findings := deps.Scanner.SanitizeForIngestion(m.BodyText)`; при `len(findings) > 0` материал не публикуется и возвращается `422 Unprocessable Entity` (без утечки секрета в ответе).
- В `POST /api/v1/proposals` и `POST /api/v1/proposals/{id}/approve`: fail-closed проверка `deps.Scanner != nil` и скан `Title` + `BodyText`; после успешного `OV.PutResource` фиксация через `rel.CommitSourceVersion` (`SourceID: ""`, `EventSpecID: pr.SpecID`, `Payload["material_id"]`, `TransitionKey: "team:proposal:" + pr.ID + ":" + pr.BlobSHA256`) + `MarkPublicationIntentResult(confirmed)`. `RejectProposal` сохраняет контракт `status = 'pending'`.
- `internal/store/queries/specs.sql`, `dbgen/specs.sql.go`, `memory.go`: `UpsertSpec` сбрасывает `status = 'draft'` только при `status = 'approved' AND approved_sha256 <> sha256Hex` (единообразно с `CommitSourceVersion`).
- `internal/jobs/publication_reconciler.go`: пропуск `revoked`/`private` материалов, fail-closed скан `Title` + `BodyText`, пересборка `PublishDirectoryOverviews` при чистом проходе (`len(errs) == 0`).

### 3. Вложенный worktree и реальный `ActorID` в `harnessd` (`internal/harness/`)
- В `internal/harness/engine.go`:
  - Helper `findSingleActiveNestedWorktree(rootDir string) string`: сканирует `<rootDir>/.worktrees/*` (включая симлинки на каталоги), игнорирует холостые worktree (`phase=spec, spec_slug=""`) и возвращает путь только если существует ровно один активный worktree и он находится в `implement` или `review` с заданным `spec_slug`.
  - В `Engine.Handle`: поля `sess` читаются под `e.mu` (без гонок с `SetDefaultActorID`); на `EventSessionStart`, `EventBeforeTurn`, `EventStop` при `sessSpecSlug == ""` и `(sessPhase == PhaseSpec || !HasSessionFile(root))` выполняется переключение на единственный активный worktree.
  - Флаг `SessionBinding.IsFallback` обеспечивает подхват реального `SessionID` при появлении `.ctx/session.json` даже после установки `defaultActorID`.
- В `internal/harness/daemon.go`:
  - `d.http` запрещает редиректы (`http.ErrUseLastResponse`); `ResolveActorFromControlPlane` проверяет схему `http`/`https` и запускается асинхронно внутри `sseLoop` (не блокирует `ln.Accept()` и автоматически повторяется при старте `control-plane` позже `harnessd`).

### 4. Настоящий merge дельт OpenSpec и очистка `openspec/specs/` (`internal/openspec/`)
- `mergeDeltaIntoBaseline(existing, delta, capName string) string`:
  - Парсит существующий файл на заголовок (`# Capability: ...`), вводный текст (если есть) и упорядоченный список требований `[]reqBlock{name, body}` из всех секций `### Requirement: <name>`. (Если в старом файле ранее уже были сырые `## ADDED/MODIFIED/REMOVED Requirements`, парсер нормализует их в единый `## Requirements`.)
  - Парсит `delta` по секциям `## ADDED Requirements`, `## MODIFIED Requirements`, `## REMOVED Requirements`:
    - `ADDED`: если требование с таким нормализованным именем уже есть -- обновляет на месте, иначе добавляет в конец.
    - `MODIFIED`: заменяет существующее требование с тем же именем на месте (или добавляет, если в базе его еще не было).
    - `REMOVED`: удаляет требование с тем же именем из списка.
  - Рендерит чистый базовый файл: `# Capability: <capName>\n\n## Requirements\n\n` + актуальные блоки `### Requirement: ...`.
- Очистка `openspec/specs/`:
  - Удаляются 3 устаревших каталога-заглушки: `action-pages-delivery-and-web-sunset`, `fast-docker-web-ui`, `team-web-ui`.
  - В оставшихся 7 каталогах (`action-pages`, `docker-runtime-and-proxy`, `operator-tui`, `remote-sdd-harness`, `task-context-assembly`, `team-context-hub`, `tui-cli`) устраняются дублирующие `# Capability:` / сырые `## ADDED/MODIFIED/REMOVED` блоки и противоречия; проверяется `openspec.ValidateAllActive`.

## Code Map

- `internal/store/postgres_reliability.go`, `internal/store/memory_reliability.go` -- хеш `page_secret_hash`, `makePageToken` с `leaseToken`, персистентный `handoff_pinned`.
- `internal/store/queries/{proposals,specs}.sql`, `internal/store/dbgen/{proposals,specs}.sql.go`, `internal/store/memory.go` -- `RejectProposal` из `publishing`, сброс `specs.status` в `draft` при смене SHA.
- `internal/mcp/server.go` -- fail-closed скан `Title` + `Body` в `sdd_propose_note`.
- `internal/api/server.go` -- fail-closed скан в `republish_openviking`, публикация `proposals/approve` через `CommitSourceVersion`.
- `internal/jobs/publication_reconciler.go` -- пересборка directory overviews после `ReconcileAuthoritativeProjections`.
- `internal/harness/engine.go`, `internal/harness/daemon.go` -- авто-резолв единственного активного вложенного worktree и определение реального `ActorID` через `/api/v1/me`.
- `internal/openspec/openspec.go` -- настоящий структурный merge дельт `ADDED`/`MODIFIED`/`REMOVED`.
- `openspec/specs/` -- удаление 3 мертвых каталогов и очистка 7 базовых спецификаций.
- Тесты: `internal/store/reliability_test.go` (или `core_integrity_test.go`), `internal/mcp/server_test.go`, `internal/api/core_integrity_test.go`, `internal/harness/nested_worktree_actor_test.go`, `internal/openspec/openspec_test.go`.

## Spec Change Log

<!-- Append-only -->
- [2026-12-07 | SDD-8 | spec alignment]: Уточнено требование по `proposals/approve`: сохранен существующий контракт `TestConcurrentReviewHasOneDecision` (`publishing` не допускает `RejectProposal` и не публикуется в поиск до `OV.PutResource`), а после успешного `OV.PutResource` запись фиксируется через `CommitSourceVersion` (`SourceID=""`, без нарушения FK `materials.source_id`) для регистрации в `uri_ownership` и `publication_intents`.
- [2026-12-07 | SDD-8 | spec alignment]: Авто-резолв единственного вложенного worktree в `harnessd` ограничен фазами `implement`/`review` с привязанной спецификацией (при `phase=spec` корневой репозиторий сохраняет сводку `Linked worktrees/tasks` с прогрессом задач, сохраняя контракт `TestGuidanceIncludesLinkedWorktreesAndAutoFetchesOnFirstBeforeTurn`).

## Review Triage Log

<!-- Append-only -->
- [2026-12-07 | Loop 1 | BH-1/EC-7 HIGH | fixed]: Сериализованы переходы `handoff_pinned` в `PGStore` под `handoffMu` (без гонки между `Unlock` и `UPDATE`), а `PruneEvents`/`minProtectedCursorLocked` ограничены `max_expires_at` (исключен вечный pin после крэша). Добавлен `subtle.ConstantTimeCompare` для токенов (BH-3).
- [2026-12-07 | Loop 1 | BH-2/EC-10 MEDIUM | fixed]: `UpsertSpec` выровнен с `CommitSourceVersion` (`approved -> draft` только при `approved_sha256 <> sha256`, без лишнего инкремента `revision`).
- [2026-12-07 | Loop 1 | BH-4/EC-1 HIGH | fixed]: Добавлен fail-closed скан `Title` + `BodyText` в `republish_openviking`, `approve-proposal` и `publication_reconciler`; добавлена проверка `deps.Scanner == nil` в `create-proposal` и `approve-proposal`; валидация `Title`/`Body`/`Kind` в MCP `sdd_propose_note`.
- [2026-12-07 | Loop 1 | BH-5 HIGH | fixed]: `ReconcilePendingPublications` и `ReconcileAuthoritativeProjections` теперь пропускают `revoked` и `private` материалы; `PublishDirectoryOverviews` вызывается только при чистом проходе (`len(errs) == 0`).
- [2026-12-07 | Loop 1 | BH-6/EC-2 HIGH | fixed]: Добавлен `AtomicIngestInput.EventSpecID` и авто-заполнение `material_id` в `CommitSourceVersion`, сохранены `SpecID` и `material_id` в `EventContextUpdated`.
- [2026-12-07 | Loop 1 | BH-7/BH-8/BH-9/EC-4/EC-8 HIGH | fixed]: Убрана блокировка старта `ln.Accept()` -- `ResolveActorFromControlPlane` перенесен в `sseLoop` с ретраем и запретом 30x редиректов; устранены data race на `*SessionBinding` и `d.cfg.ActorID`; добавлен `IsFallback` для подхвата `SessionID`; исправлены граничные случаи `findSingleActiveNestedWorktree` (`implement`/`review`, симлинки, холостые worktree, отсутствие `.ctx/session.json` в корне).
- [2026-12-07 | Loop 1 | BH-10/BH-11/BH-12/EC-3/EC-9 HIGH | fixed]: Реализован CommonMark-парсинг fenced code blocks (`` ` `` и `~`, длина >= 3, однострочный код), сохранение вводных разделов (`## Purpose`/`## Overview`), сброс `mode=ADD` на `#` и `##`, убрано побочное переписывание несвязанных файлов в `ArchiveChange`; добавлена явная дельта `docker-runtime-and-proxy` для удаления 2 устаревших Web SPA требований.
- [2026-12-07 | Loop 1 | EC-5/EC-6/EC-10 HIGH | fixed]: Синхронизированы `proposal.md`, `design.md`, `specs/team-context-hub/spec.md`, дополнены тесты (`EventSessionStart`, `EventStop`, `phase=review`, `phase=spec`, `Title` scan, `revoked` skip, `PGStore` integrity, CommonMark fences и `ValidateSpecMarkdown`).

## Verification Strategy

- `go test -race ./...` через `ctx agent check --dir <wt>`:
  - `recovery_leases`: проверка, что `page_secret_hash` является SHA-256 hex, `page_token` привязан к `leaseToken` (чужой `leaseToken` не валидирует токен), а `handoff_pinned` защищает события от `PruneEvents` и сбрасывается после освобождения.
  - `MCP sdd_propose_note`: секрет/PII в `Title` или `scanner == nil` -> fail-closed отказ.
  - `republish_openviking`: `scanner == nil` -> `503`, секрет в материале -> `422` без отправки в `OV.PutResource`.
  - `proposals/approve`: создает `uri_ownership` + `publication_intents`, при сбое OpenViking переходит в `degraded` и восстанавливается `ReconcilePendingPublications`, а также допускает `reject` из `publishing`.
  - `UpsertSpec`: смена `current_sha256` переводит `approved -> draft`.
  - `harnessd`: единственный активный worktree в `.worktrees/` автоматически подхватывается на `SessionStart`/`BeforeTurn`/`Stop`; при 2 активных worktree резолв остается на корне; `Daemon` подтягивает реальный `actor_id` с `/api/v1/me`, и `BroadcastNoticeForActors` доставляет SSE-уведомление в `BeforeTurn`.
  - `openspec`: `mergeDeltaIntoBaseline` корректно применяет `ADDED`, `MODIFIED` (замена на месте без дубля), `REMOVED` (удаление блока) и не оставляет сырых delta-заголовков; `openspec.ValidateAllActive` на корне репозитория дает 0 ошибок.
- `ctx agent spec validate --dir <wt> --change core-integrity-and-spec-merge`.

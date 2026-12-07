# Proposal: Волна 1 -- целостность хранилища, сканера, harnessd и настоящий merge OpenSpec (`core-integrity-and-spec-merge`)

## Why

В ходе полного аудита моделей данных, API и рабочего процесса `sdd-harness` выявлены 7 системных дефектов целостности и безопасности, которые накапливают дрейф между базой данных, OpenViking, `harnessd` и `openspec/specs/`:
1. `recovery_leases.page_secret_hash` в PostgreSQL хранит сырой секрет вместо хеша, а `handoff_pinned` хранится только в памяти процесса.
2. MCP `sdd_propose_note` не сканирует `Title` на PII/секреты, а `POST /api/v1/sources/sync {republish_openviking: true}` полностью обходит `Scanner`.
3. `POST /api/v1/proposals/{id}/approve` обходит `CommitSourceVersion`/`uri_ownership`, из-за чего реконсилятор не поддерживает сходимость командных решений в OpenViking; `UpsertSpec` не сбрасывает статус `approved -> draft` при смене `current_sha256`; реконсилятор не фильтрует `revoked`/`private` материалы и не сканирует `Title`.
4. `harnessd` при работе из корня репозитория с единственным активным вложенным worktree (`.worktrees/feat-<slug>`) всегда резолвит корневую сессию (`phase=spec, spec=none`) для `SessionStart`/`BeforeTurn`/`Stop`, а дефолтный `ActorID` (`dev`/`agent-host`) не совпадает с реальным актором `control-plane`, из-за чего целевые SSE-уведомления молча теряются.
5. `internal/openspec/openspec.go` (`mergeDeltaIntoBaseline`) не сливает дельты `MODIFIED`/`REMOVED`, а буквально дописывает сырой файл дельты в конец `openspec/specs/<cap>/spec.md`, превращая базовые спецификации в журнал противоречий.

Эти проблемы нужно устранить в первую очередь (Волна 1), чтобы последующие волны переосмысления (`tasks`, единый движок решений, очистка legacy) опирались на корректный фундамент и чистые базовые спецификации.

## What Changes

1. **Надежность `recovery_leases` (`internal/store/{postgres,memory}_reliability.go`):**
   - В `recovery_leases.page_secret_hash` сохранять только `HashToken(pageSecret)` (SHA-256 hex), а `page_token` вычислять детерминированно от `(snapshotID, leaseToken, pageSecretHash, offset)` -- без хранения открытых секретов в БД.
   - В `ValidateRecoveryHandoff` персистить `handoff_pinned = TRUE` в БД (и сбрасывать в `FALSE` при освобождении последнего активного пина по `snapshot_id`).
2. **Fail-closed сканер и единый контур публикации `proposals` + `UpsertSpec`:**
   - В `internal/mcp/server.go` (`sdd_propose_note`) проверять `scanner == nil` fail-closed и сканировать и `Title`, и `Body`.
   - В `internal/api/server.go` (`POST /api/v1/sources/sync {republish_openviking: true}`) требовать `deps.Scanner != nil` и сканировать каждый материал перед `OV.PutResource` fail-closed.
   - В `POST /api/v1/proposals/{id}/approve` повторно сканировать `Title` и `BodyText` fail-closed и после успешного `OV.PutResource` фиксировать материал через `CommitSourceVersion` (`uri_ownership` + `publication_intents`, сохраняя `SpecID` и `material_id` в событии и сохраняя необратимость `publishing`).
   - В `UpsertSpec` (`queries/specs.sql`, `postgres.go`, `memory.go`) сбрасывать `approved -> draft` при несовпадении `approved_sha256` с новым `current_sha256` (единообразно с `CommitSourceVersion`).
   - В `ReconcilePendingPublications` и `ReconcileAuthoritativeProjections` блокировать `revoked`/`private` материалы, сканировать `Title` + `BodyText` fail-closed и пересобирать `.abstract.md`/`.overview.md` при чистом проходе.
3. **Умный резолв вложенного worktree и реального `ActorID` в `harnessd`:**
   - В `internal/harness/engine.go`: на `SessionStart`, `BeforeTurn` и `Stop`, если корневой репозиторий находится в холостом состоянии (`SpecSlug == ""`) и в `.worktrees/` существует ровно один активный worktree в фазе `implement`/`review` с привязанной спецификацией, автоматически резолвить сессию на этот worktree (при `>1` активном worktree -- сохранять корневую сессию без двусмысленного выбора).
   - В `internal/harness/daemon.go` и `engine.go`: неблокирующе (в `sseLoop` с повторами при переподключении и запретом 30x редиректов) определять реальный `actor_id` через `GET /api/v1/me` и использовать его как fallback вместо `"dev"` / `"agent-host"` / `"unknown"`, чтобы `BroadcastNoticeForActors` доставлял SSE-уведомления.
4. **Настоящий merge дельт OpenSpec и очистка `openspec/specs/`:**
   - Переписать `mergeDeltaIntoBaseline` в `internal/openspec/openspec.go`: корректный CommonMark-парсинг fenced code blocks (`` ` `` и `~`), сохранение вводных разделов, парсинг `## ADDED/MODIFIED/REMOVED Requirements` по имени блока `### Requirement: <name>` без залипания `mode=REMOVE`.
   - Удалить 3 мертвых каталога-заглушки из `openspec/specs/` (`action-pages-delivery-and-web-sunset`, `fast-docker-web-ui`, `team-web-ui`) и через дельту `docker-runtime-and-proxy` удалить два устаревших требования сборки Web SPA.

## Boundaries & Constraints

- **Always:**
  - Сохранить обратную совместимость `recovery.v1` протокола и всех существующих контрактов сходимости `ReconcileAuthoritativeProjections`.
  - Fail-closed поведение при `scanner == nil` или обнаружении секретов во всех путях публикации (MCP, REST, `republish_openviking`, реконсилятор).
  - При `>1` активных worktree в `.worktrees/` `harnessd` никогда не должен «угадывать» случайный worktree.
  - Использовать обычную клавиатурную пунктуацию и покрывать каждый новый сценарий автотестами (`go test -race ./...`).
- **Ask First:**
  - Изменение формата wire-протокола `recovery.v1` или удаление публичных REST-маршрутов (это относится к Волне 4, не к Волне 1).
- **Never:**
  - Не хранить plaintext-секреты в колонках `*_hash` PostgreSQL.
  - Не дописывать сырые секции `## ADDED/MODIFIED/REMOVED Requirements` в конец базовых `openspec/specs/<cap>/spec.md`.

## Non-Goals

- Объединение `tasks` и `.ctx/session.json` (Волна 2).
- Объединение `/p/{id}` и `/review/{id}` в единый движок решений (Волна 3).
- Удаление legacy TUI (`tui/workbench`), `context_explorer` и перегенерация `sqlc` для всех 26 таблиц (Волна 4).

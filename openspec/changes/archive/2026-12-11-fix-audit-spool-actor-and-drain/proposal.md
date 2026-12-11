---
owned_paths:
  - internal/harness/audit_spool.go
  - internal/harness/daemon.go
  - internal/harness/engine_sessions.go
  - internal/harness/audit_spool_drain_test.go
  - cmd/ctx/human_cmd.go
  - cmd/ctx/worktree_audit_cmd.go
---

# Proposal: Устранение заклинивания `audit_spool` из-за placeholder `actor_id` и ускорение drain

## Why

В рабочем `CTX Daemon` буфер `~/.ctx/state/audit_spool/events/` накопился до **19 024** неотправленных событий, а `~/.ctx/daemon.log` каждые 30 секунд фиксирует отказ `HTTP 403 (detail="producer unbound, revoked, or unauthorized for actor")`.

Диагностика показала 4 взаимосвязанные первопричины:
1. `cmd/ctx/human_cmd.go:278` (`UnlockCmd`) и `cmd/ctx/worktree_audit_cmd.go:152` (`AuditReconcileCmd`) задают `Operator default:"dev"`, поэтому каждый `ctx unlock` записывает в буфер событие `audit.reconcile` с `actor_id="dev"`, даже когда токен принадлежит `admin`.
2. `internal/harness/engine_sessions.go:268-270` (`refreshSessionFromDisk`) перезаписывает реальный `s.ActorID` обратно на placeholder `"dev"` из `.ctx/session.json`.
3. `internal/harness/daemon.go:334-339` запускает `auditLoop` и прием хуков до завершения `ResolveActorFromControlPlane`, из-за чего ранние события пишутся с `actor_id="unknown"`.
4. `PGStore.InsertAuditV1Batch` (`internal/store/postgres_audit_stream.go:92-94`) справедливо отклоняет батч с `HTTP 403`, если хотя бы одно событие имеет чужой `actor_id`. Так как `AuditSpool.FlushOnce` всегда берет 20 самых старых файлов, одна запись с `"dev"`/`"unknown"` (или один битый JSON) навсегда блокирует всю очередь (`head-of-line blocking`), а сам `auditLoop` после снятия блокировки сливает всего 20 событий раз в 2 секунды (~32 минуты на 19 000 записей).

## What Changes

- **`internal/harness/audit_spool.go`:**
  - Добавить `FlushOnceForActor(ctx, httpClient, controlPlaneURL, token, authActorID, maxBatch)` (сохранив обратную совместимость `FlushOnce`):
    - перед отправкой нормализует локальные placeholder-значения `actor_id` (`""`, `"unknown"`, `"dev"`, `"agent-host"`) на подтвержденный `authActorID` с пересчетом канонического RFC 8785 `payload_hash` (без потери событий и без изменения `event_id` / `occurred_at`);
    - перемещает синтаксически битые JSON-файлы в `audit_spool/quarantine/` вместо бесконечного заклинивания буфера;
    - при отказе батча с `HTTP 403` отличает отзыв/неавторизованность самого `producer_id` (все записи уже имеют `authActorID` -> fail-closed удержание и backoff) от единичных записей чужого не-placeholder актора (изоляция только чужих записей в `audit_spool/quarantine/`, чтобы валидный поток продолжал доставляться);
    - добавить `QuarantinedCount() int` для прозрачной диагностики.
- **`internal/harness/daemon.go`:**
  - На старте `Daemon.Start` синхронно (с коротким таймаутом `1.5s`) вызывать `ResolveActorFromControlPlane` до запуска `auditLoop`, а также дорезолвить актора в `auditLoop`, если он еще placeholder.
  - Передавать `d.currentActorID()` в `FlushOnceForActor`.
  - Увеличить размер батча до `100` событий и в `auditLoop` при наличии бэклога (`flushed >= 100`) продолжать слив с короткой паузой `50ms` вместо `2s`.
- **`internal/harness/engine_sessions.go`:**
  - В `refreshSessionFromDisk` не затирать реальный не-placeholder `s.ActorID` значением-заглушкой (`isPlaceholderActorID(loaded.ActorID)`).
- **`cmd/ctx/human_cmd.go` и `cmd/ctx/worktree_audit_cmd.go`:**
  - В `UnlockCmd` и `AuditReconcileCmd` резолвить реальный `actor_id` оператора (явный `--operator` / `$SDD_ACTOR_ID` -> `GET /api/v1/me` -> `config.yaml` -> fallback `"dev"` только в офлайне).
  - В `AuditStatusCmd` (`ctx audit status` / `ctx agent audit`) выводить количество записей в карантине, если оно `> 0`.
- **`internal/harness/audit_spool_drain_test.go`:**
  - Автоматизированные тесты на нормализацию placeholder `actor_id` с проверкой `ParseAndValidateAuditV1Request`, изоляцию битого JSON и чужого актора в `quarantine/`, fail-closed сохранение при отзыве `producer_id`, сохранение `s.ActorID` при `refreshSessionFromDisk` и быстрый drain бэклога.

## Boundaries & Constraints

- **Always:**
  - Серверная защита от спуфинга (`PGStore.InsertAuditV1Batch` и `MemoryStore.InsertAuditV1Batch`) остается полностью неизменной.
  - Записи из `quarantine/` никогда не удаляются молча -- они сохраняются на диске с правами `0600` в каталоге `0700` и отображаются в `ctx agent audit`.
  - Все тесты герметичны (`t.TempDir()`) и проходят под `go test -race`.
- **Ask First:**
  - Любые изменения серверного API `/api/v1/audit/batch`, схемы БД или контракта `audit.v1` (не планируются).
- **Never:**
  - Не удалять валидные события аудита без точного `audit.v1` подтверждения сервера.
  - Не перемаркировывать чужих реальных (не-placeholder) пользователей на текущего актора.

## Non-Goals

- Изменение серверного кода `internal/store/` и `internal/api/reliability_audit.go`.
- Изменение логики LaunchAgent / `ctx hook` auto-spawn.

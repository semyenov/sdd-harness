# Design: Устранение заклинивания `audit_spool` из-за placeholder `actor_id` и ускорение drain

## Architecture

### 1. Нормализация placeholder `actor_id` и карантин в `AuditSpool` (`internal/harness/audit_spool.go`)

- В структуру `AuditSpool` добавляется `quarantineDir = filepath.Join(root, "quarantine")` (создается с правами `0700` при `OpenAuditSpool`).
- Новый метод `FlushOnceForActor(ctx, httpClient, controlPlaneURL, token, authActorID string, maxBatch int) (int, error)` (существующий `FlushOnce` вызывает `FlushOnceForActor(..., "")`):
  1. Читает до `maxBatch` самых старых `.json` файлов из `eventsDir`.
  2. Если конкретный файл не парсится как `SpooledAuditRecord` или не имеет валидного `payload` -- перемещает только этот битый файл в `quarantineDir` (`os.Rename` с fallback copy+remove) и продолжает сборку батча из валидных файлов (если все выбранные оказались битыми, возвращает `0, nil` для немедленного перехода к следующим файлам).
  3. Если передан непустой не-placeholder `authActorID` (`!isPlaceholderActorID(authActorID)`):
     - для каждой записи проверяется `recActor := rec.Payload["actor_id"]`;
     - если `isPlaceholderActorID(recActor)` (т.е. `""`, `"unknown"`, `"dev"`, `"agent-host"`), вызывается `rebindPlaceholderActorRecord(rec, authActorID)`: восстанавливается `contracts.AuditEvent` из `rec.Payload`, выставляется `ev.ActorID = authActorID`, пересчитываются `CanonicalAuditPayloadMap` и `CanonicalAuditPayloadBytes` (`PayloadHash`), сохраняя исходные `EventID`, `OccurredAt` и все остальные поля;
     - если `recActor != authActorID` и `!isPlaceholderActorID(recActor)` (реальный другой пользователь, например после смены профиля), запись сразу помечается как `foreignActorFiles`. Если в выбранной пачке есть хотя бы один файл `authActorID`, в сеть отправляется чистая пачка файлов `authActorID`, а `foreignActorFiles` изолируются в `quarantineDir` (чтобы чужой старый профиль не блокировал текущего пользователя и при этом записи не пропадали с диска). Если вся пачка состоит из `foreignActorFiles`, они также переносятся в `quarantineDir` (при условии, что `authActorID` подтвержден сервером).
  4. Отправляет батч на `POST /api/v1/audit/batch` и строго проверяет `contracts.ValidateAuditV1Ack`.
  5. При `HTTP 403` на чистой пачке (где все события уже принадлежат `authActorID`) возвращает ошибку и **удерживает** весь батч без помещения в карантин (значит, сам `producer_id` отозван или не привязан).
  6. При `HTTP 200` и валидном ACK удаляет подтвержденные файлы из `eventsDir` и вызывает `syncDir`.
- Метод `QuarantinedCount() int` подсчитывает `.json` файлы в `quarantineDir`.

### 2. Быстрый drain и ранний резолв актора (`internal/harness/daemon.go`, `internal/harness/engine_sessions.go`)

- Константы в `internal/harness/daemon.go`:
  - `auditBatchSize = 100`
  - `auditDrainYield = 50 * time.Millisecond`
- В `Daemon.Start(ctx)`: до запуска `auditLoop` при `!d.cfg.IsLocalMode() && isPlaceholderActorID(d.currentActorID()) && strings.TrimSpace(d.cfg.Token) != ""` выполняется `ResolveActorFromControlPlane` с таймаутом `1.5s`.
- В `Daemon.auditLoop(ctx)`:
  - если `isPlaceholderActorID(d.currentActorID()) && strings.TrimSpace(d.cfg.Token) != ""`, пытается выполнить `ResolveActorFromControlPlane`;
  - вызывает `flushed, err := d.spool.FlushOnceForActor(flushCtx, d.http, d.cfg.ControlPlaneURL, d.cfg.Token, d.currentActorID(), auditBatchSize)`;
  - при `err == nil && flushed >= auditBatchSize` устанавливает `wait = auditDrainYield` (`50ms`), иначе `wait = auditPollInterval` (`2s`).
- В `refreshSessionFromDisk` (`internal/harness/engine_sessions.go:268-270`):
  - обновляет `s.ActorID = loaded.ActorID` только если `!isPlaceholderActorID(loaded.ActorID) || isPlaceholderActorID(s.ActorID)`.

### 3. Резолв оператора в `ctx unlock` и `ctx audit reconcile` (`cmd/ctx/human_cmd.go`, `cmd/ctx/worktree_audit_cmd.go`)

- В `UnlockCmd` и `AuditReconcileCmd` убрать `default:"dev"` у `Operator` (оставить `env:"SDD_ACTOR_ID"`).
- Добавить общий helper `resolveAuditOperatorID(ctx, cli, explicit string) string`:
  1. если `explicit` не placeholder -> вернуть `explicit`;
  2. попытаться получить `actor.ID` через `GET /api/v1/me` (таймаут `1.5s`);
  3. иначе проверить `userCfg.ActorID` из `~/.ctx/config.yaml` (если не placeholder);
  4. fallback: `"dev"` (только при полном офлайне).
- В `AuditStatusCmd.Run`: если `spool.QuarantinedCount() > 0`, выводить строку `В карантине: <N> (каталог audit_spool/quarantine/)`.

## Code Map

- `internal/harness/audit_spool.go` — `quarantineDir`, `FlushOnceForActor`, `rebindPlaceholderActorRecord`, `QuarantinedCount`.
- `internal/harness/daemon.go` — синхронный стартовый `ResolveActorFromControlPlane`, батч `100` и быстрый `50ms` drain бэклога в `auditLoop`.
- `internal/harness/engine_sessions.go` — защита `s.ActorID` от затирания заглушкой в `refreshSessionFromDisk`.
- `internal/harness/audit_spool_drain_test.go` — unit- и интеграционные тесты всех сценариев.
- `cmd/ctx/human_cmd.go` — `resolveAuditOperatorID` в `UnlockCmd`.
- `cmd/ctx/worktree_audit_cmd.go` — `resolveAuditOperatorID` в `AuditReconcileCmd` и вывод `В карантине` в `AuditStatusCmd`.

## Verification Strategy

1. `go test -race ./internal/harness/... ./cmd/ctx/...`
2. `go vet ./internal/harness/... ./cmd/ctx/...`
3. `ctx agent spec validate --dir <wt> --change fix-audit-spool-actor-and-drain`
4. `ctx agent arch check --dir <wt>`

## Spec Change Log

## Review Triage Log

- 2026-12-11 (pass 1/5, self-review blind+edge): intent_gap=0, bad_spec=0, patch=1, defer=0, reject=0; addressed_findings=[internal/harness/daemon.go:599 устранен лишний вызов os.ReadDir через PendingCount() при flushed >= auditBatchSize во время слива большого бэклога]. Проверены сохранение защиты os.OpenRoot от symlinks в audit_spool_root_test.go, отсутствие ослабления серверного anti-spoofing, герметичность тестов и пересчет канонического RFC 8785 payload_hash.

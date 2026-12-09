# Delta Spec: harnessd-merge-audit-and-spec-ergonomics

## ADDED Requirements

### Requirement: Экспоненциальный backoff на базе `cenkalti/backoff/v5` в фоновых циклах `harnessd`
`Daemon.sseLoop` and `Daemon.auditLoop` in `internal/harness/daemon.go` SHALL use `github.com/cenkalti/backoff/v5` (`backoff.ExponentialBackOff`) instead of hand-rolled `backoff *= 2` arithmetic, with bounded jitter (`RandomizationFactor = 0.2`, `Multiplier = 2`), `InitialInterval = 500ms` / `MaxInterval = 15s` for `sseLoop`, and `InitialInterval = 2s` / `MaxInterval = 30s` for `auditLoop`. `sseLoop` SHALL reset the backoff state when `consumeSSEOnce` returns `nil` and SHALL stop wait timers cleanly on context cancellation. `auditLoop` SHALL reset the backoff state to the base poll interval (`2s`) whenever the spool is empty or `FlushOnce` succeeds.

#### Scenario: `sseLoop` и `auditLoop` используют предсказуемый экспоненциальный backoff с ограничением `MaxInterval` и сбросом `Reset()`
- **GIVEN** сконфигурированные экземпляры `newSSEBackOff()` (`InitialInterval=500ms`, `MaxInterval=15s`) и `newAuditBackOff()` (`InitialInterval=2s`, `MaxInterval=30s`)
- **WHEN** последовательно запрашиваются интервалы `NextBackOff()` при серии ошибок, а затем вызывается `Reset()` после успешной операции
- **THEN** интервалы растут экспоненциально в пределах диапазона джиттера `[0.8x, 1.2x]`, базовый интервал не превышает `MaxInterval` (`15s` для SSE и `30s` для аудита), а после `Reset()` следующий интервал возвращается в окрестность `InitialInterval`.

### Requirement: Ограниченные TTL LRU-кэши дедупликации в `DesktopNotifier` и `WakeRouter`
`DesktopNotifier.seen` in `internal/harness/notify.go` and `WakeRouter` deduplication/rate-limit state (`seenSeq`, `lastWake`) in `internal/harness/wake.go` SHALL use bounded `github.com/hashicorp/golang-lru/v2/expirable` (`*expirable.LRU`) caches instead of unbounded maps or manual `sort.Slice` pruning loops. `DesktopNotifier` SHALL bound `seen` to at most `1024` entries with a `5m` default TTL while preserving atomic check-and-insert under mutex protection. `WakeRouter` SHALL bound both `seenSeq` (monotonic `(target, event.Seq)` deduplication) and `lastWake` (per-target rate-limit timestamps with cache TTL `max(rateLimit, 10s)`) to at most `2048` entries while preserving exact `now.Sub(last) < rateLimit` enforcement and zero-PII guarantees.

#### Scenario: `DesktopNotifier` дедуплицирует уведомления в окне TTL и не растет неограниченно
- **GIVEN** `DesktopNotifier` с `expirable.LRU` и заданным окном TTL
- **WHEN** для одного `pageID` приходят два уведомления в пределах TTL, затем более `1024` уникальных `pageID`, а затем повторное уведомление после истечения TTL
- **THEN** дубликат в пределах TTL подавляется, размер кэша `seen` не превышает `1024` записей, а после истечения TTL уведомление для того же `pageID` снова доставляется.

#### Scenario: `WakeRouter` ограничивает память кэша дедупликации и сохраняет дедуп `(target, seq)` и rate-limit
- **GIVEN** `WakeRouter` с `expirable.LRU` для `seenSeq` и `lastWake` (лимит `2048` записей) и настроенным `rateLimit`
- **WHEN** через `WakeRouter` проходит более `2048` уникальных целей пробуждения, а для активной цели приходят повтор того же `event.Seq` и новое событие в пределах `rateLimit`
- **THEN** количество записей в `seenSeq` и `lastWake` не превышает `2048`, повтор того же `event.Seq` и событие в пределах `rateLimit` отклоняются, а после прохождения `rateLimit` событие с большим `event.Seq` доставляется без утечки PII или секретов.

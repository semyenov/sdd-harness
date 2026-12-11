# Capability: security-and-audit

## ADDED Requirements

### Requirement: Устойчивый слив `audit_spool` без заклинивания на placeholder `actor_id` и битых записях
Надежный локальный буфер аудита (`internal/harness/audit_spool.go`) и цикл отправки `CTX Daemon` (`internal/harness/daemon.go`) SHALL предотвращать вечное заклинивание очереди (head-of-line blocking) без ослабления серверной защиты от спуфинга:
- при передаче подтвержденного сервером не-placeholder `authActorID` метод `FlushOnceForActor` перепривязывает локальные записи с placeholder-значениями `actor_id` (`""`, `"unknown"`, `"dev"`, `"agent-host"`) на `authActorID` и пересчитывает их канонический RFC 8785 `payload_hash`, сохраняя исходные `event_id` и `occurred_at`;
- синтаксически поврежденные файлы буфера и записи, принадлежащие другому не-placeholder пользователю (при известном `authActorID`), изолируются в локальный каталог `audit_spool/quarantine/` (с правами `0700`/`0600`) вместо молчаливого удаления или вечной блокировки валидных событий, а счетчик карантина отображается в `ctx audit status` / `ctx agent audit`;
- если сервер возвращает `HTTP 403` на пачку, где все события уже соответствуют `authActorID`, батч удерживается fail-closed без помещения в карантин;
- `refreshSessionFromDisk` не перезаписывает реальный `s.ActorID` значением-заглушкой из `.ctx/session.json`, а `UnlockCmd` и `AuditReconcileCmd` определяют реального оператора через `CTX Hub` (`/api/v1/me`) или `config.yaml` до записи `audit.reconcile`;
- `auditLoop` отправляет батчи до `100` событий и при наличии бэклога продолжает слив с короткой паузой (`50ms`) вместо двухсекундного ожидания между каждым батчем.

#### Scenario: Старые записи с placeholder `actor_id` и битый файл не блокируют доставку валидных событий
- **GIVEN** буфер `audit_spool` содержит битый JSON-файл, старую запись с `actor_id="dev"` и валидную запись с `actor_id="admin"`
- **WHEN** `CTX Daemon` вызывает `FlushOnceForActor` с подтвержденным `authActorID="admin"` против строгого валидатора `audit.v1`
- **THEN** битый файл перемещается в `audit_spool/quarantine/`, запись с `"dev"` пересчитывается с `actor_id="admin"` и валидным RFC 8785 `payload_hash`, обе валидные записи получают точное подтверждение сервера и удаляются из `events/`
- **AND** `PendingCount()` становится `0`, а `QuarantinedCount()` равен `1`

#### Scenario: Отзыв `producer_id` удерживает валидный батч fail-closed без карантина
- **GIVEN** буфер `audit_spool` содержит валидные записи с `actor_id="admin"`, а сервер отклоняет `POST /api/v1/audit/batch` с `HTTP 403`
- **WHEN** вызывается `FlushOnceForActor` с `authActorID="admin"`
- **THEN** метод возвращает ошибку `HTTP 403`, все валидные записи остаются в `events/` и `QuarantinedCount()` остается `0`

# Capability: team-context-hub

## ADDED Requirements

### Requirement: Отклонение предложения с защитой конкурентного доступа по точному SHA-256
Сервис `control-plane` SHALL предоставлять эндпоинт `POST /api/v1/proposals/{id}/reject`, позволяющий аутентифицированному `admin` отклонять предложение в статусе `pending` только когда `expected_sha256` совпадает с текущим `blob_sha256` предложения, без публикации предложения в `materials` или OpenViking `viking://resources/team/`.

#### Scenario: Администратор отклоняет ожидающее предложение по точному SHA-256
- **GIVEN** существует предложение в статусе `pending` с `id = P1` и `blob_sha256 = H1`
- **WHEN** `admin` вызывает `POST /api/v1/proposals/P1/reject` с `expected_sha256 = H1` и опциональным `reason`
- **THEN** `control-plane` переводит статус предложения в `rejected`, записывает `reviewed_by` и `reviewed_at`, ничего не публикует в OpenViking или `materials` и добавляет событие `proposal.rejected` в `events`

#### Scenario: Отклонение предложения при устаревшем SHA-256 или без прав admin блокируется
- **GIVEN** существует предложение в статусе `pending` с `id = P1` и `blob_sha256 = H1`
- **WHEN** `member` или `viewer` вызывает `POST /api/v1/proposals/P1/reject`, ЛИБО `admin` передает `expected_sha256 = H2`
- **THEN** `control-plane` возвращает HTTP `403 Forbidden` для вызывающих без прав admin или HTTP `409 Conflict` при несовпадении хеша и оставляет предложение в статусе `pending`

### Requirement: Эндпоинты чтения для Admissions и отредактированной телеметрии аудита хуков
Сервис `control-plane` SHALL предоставлять эндпоинты `GET /api/v1/admissions` (с фильтрацией по `spec_id` и `limit`) и `GET /api/v1/audit` (с фильтрацией по `session_id`, `decision` и `limit`) для аутентифицированных акторов (`admin`, `member`, `viewer`), возвращая записи детерминированной верификации и отредактированные события аудита хуков в порядке от новых к старым.

#### Scenario: Аутентифицированный актор запрашивает последние Stop-gate admissions
- **GIVEN** admissions были записаны через `POST /api/v1/admissions` для спецификаций `spec-a` и `spec-b`
- **WHEN** аутентифицированный актор вызывает `GET /api/v1/admissions?spec_id=spec-a&limit=10`
- **THEN** `control-plane` возвращает HTTP `200 OK` с записями admissions для `spec-a`, отсортированными по `created_at` по убыванию, включая сводки проверок по шагам

#### Scenario: Аутентифицированный актор запрашивает отредактированную телеметрию аудита хуков
- **GIVEN** `harnessd` загрузил отредактированные события аудита хуков через `POST /api/v1/audit/batch`
- **WHEN** аутентифицированный актор вызывает `GET /api/v1/audit?decision=deny&limit=50`
- **THEN** `control-plane` возвращает HTTP `200 OK` с соответствующими отредактированными записями `AuditEvent` (только хеши, идентификаторы, пути, решения и причины), отсортированными по `occurred_at` по убыванию

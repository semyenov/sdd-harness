# Delta Specification: team-context-hub

## ADDED Requirements

### Requirement: Потоковый экспорт журнала аудита в CSV
Система SHALL предоставлять HTTP-эндпоинт `GET /api/v1/audit/export.csv`, который потоково выгружает записи `audit_events` в формате RFC 4180 CSV (`Content-Type: text/csv; charset=utf-8`, `Content-Disposition: attachment; filename="audit-export.csv"`, `Cache-Control: no-store`) с использованием курсорной батчевой выборки по `(occurred_at DESC, id DESC)` и поддержкой опциональных query-фильтров `session_id`, `decision`, `from` (RFC3339) и `to` (RFC3339).

#### Scenario: Потоковая выгрузка нескольких батчей администратором
- GIVEN в `audit_events` сохранено более одного батча записей аудита (например, >500 записей)
- WHEN аутентифицированный пользователь с ролью `admin` выполняет `GET /api/v1/audit/export.csv`
- THEN сервер возвращает `200 OK` с заголовками `Content-Type: text/csv; charset=utf-8` и `Content-Disposition: attachment; filename="audit-export.csv"`
- AND тело ответа содержит строку заголовков CSV и все соответствующие записи в порядке `occurred_at DESC, id DESC` без усечения до одного батча

#### Scenario: Фильтрация экспорта по параметрам запроса
- GIVEN в `audit_events` есть записи с разными `session_id`, `decision` и `occurred_at`
- WHEN пользователь с ролью `admin` выполняет `GET /api/v1/audit/export.csv?session_id=<sid>&decision=deny&from=<rfc3339>&to=<rfc3339>`
- THEN в CSV попадают только записи, удовлетворяющие всем переданным фильтрам

### Requirement: RBAC только для роли admin на экспорт аудита
Эндпоинт `GET /api/v1/audit/export.csv` MUST быть доступен исключительно аутентифицированным пользователям с ролью `admin`; проверка аутентификации и роли MUST выполняться до отправки статуса `200 OK` и тела CSV.

#### Scenario: Неаутентифицированный запрос отклоняется с 401
- GIVEN клиент не передает валидный токен или сессию
- WHEN клиент выполняет `GET /api/v1/audit/export.csv`
- THEN сервер возвращает `401 Unauthorized` и не отправляет CSV-данные

#### Scenario: Пользователь без роли admin отклоняется с 403
- GIVEN аутентифицированный пользователь имеет роль отличную от `admin` (например, `developer` или `reviewer`)
- WHEN пользователь выполняет `GET /api/v1/audit/export.csv`
- THEN сервер возвращает `403 Forbidden` и не отправляет CSV-данные

### Requirement: Обязательное редактирование PII в экспортируемом CSV
Перед записью каждой строки CSV система MUST применять `security.RedactPII` ко всем текстовым полям записи `audit_events`, чтобы в выгрузке отсутствовали сырые email, телефоны, номера карт, счетов, СНИЛС, паспортные данные, ИНН и ОГРН.

#### Scenario: Маскирование PII в полях записи аудита
- GIVEN запись `audit_events` содержит email-адрес и номер телефона РФ в полях `reason` и `file_path`
- WHEN администратор выполняет `GET /api/v1/audit/export.csv`
- THEN соответствующие ячейки CSV содержат `[REDACTED:EMAIL]` и `[REDACTED:PHONE]` и не содержат исходных PII

### Requirement: Защита ячеек CSV от formula injection
После редактирования PII система MUST нейтрализовать потенциальные формулы в каждой текстовой ячейке CSV: если значение начинается с опасного префикса (`=`, `+`, `-`, `@`, `\t`, `\r`, в том числе после ведущих пробелов), система MUST предварять значение одинарной кавычкой `'`.

#### Scenario: Экранирование опасных префиксов формул в ячейках CSV
- GIVEN записи `audit_events` содержат в `reason` значения `=CMD|' /C calc'!A0`, `+1+1`, `-2+3`, `@SUM(1+1)` и `  =HYPERLINK("http://evil")`
- WHEN администратор выполняет `GET /api/v1/audit/export.csv`
- THEN каждая опасная ячейка в CSV начинается с префикса `'` (например, `'=CMD|' /C calc'!A0`)
- AND обычные значения без опасных префиксов остаются без лишнего префикса `'`

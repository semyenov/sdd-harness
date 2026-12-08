# Capability: ov-acl-sync-and-backup

## ADDED Requirements

### Requirement: Управление пользователями, ACL и бэкапами `.ovpack` через официальный Go SDK
When `control-plane` синхронизирует акторов `/team` с OpenViking, управляет ACL под `viking://resources` или выполняет бэкап/восстановление `.ovpack`, `internal/openviking` SHALL предоставлять опциональные интерфейсы `ACLAdmin` и `PackManager` с валидацией URI строго под `viking://resources`, валидацией уровня ACL (`read`/`write`/`manage`) и строгой валидацией имени файла `*.ovpack` без path traversal.

#### Scenario: Невалидный URI ACL или имя файла `.ovpack` с traversal отклоняются до HTTP-вызова
- **GIVEN** настроенный клиент `openviking.Client`
- **WHEN** вызывается `GrantACL` с `viking://agent/skills` или `ValidateOVPackFilename("../evil.ovpack")`
- **THEN** оба вызова завершаются ошибкой валидации без обращения к OpenViking

### Requirement: Human admin-only доступ к мутациям ACL и `.ovpack` в `control-plane`
When вызывается любой мутирующий эндпоинт `/api/v1/openviking/acl/{sync-actors,grant,revoke}` или `/api/v1/openviking/{backup,restore}`, `control-plane` MUST требовать активного человека с ролью `admin` (отклоняя `member`/`viewer` и `X-SDD-Executor-Kind: agent` с HTTP `403 Forbidden`), выполнять вызов OpenViking под `WithSystemPublisher` и фиксировать санитизированное событие в `audit_events`.

#### Scenario: Агент с токеном admin блокируется на `/api/v1/openviking/backup`, а человек-admin успешно создает бэкап с аудитом
- **GIVEN** зарегистрированный активный `admin`
- **WHEN** сначала отправляется `POST /api/v1/openviking/backup` с заголовком `X-SDD-Executor-Kind: agent`, а затем от человека-админа с `filename="snap-1.ovpack"`
- **THEN** запрос агента получает HTTP `403 Forbidden`, а запрос человека-админа вызывает `BackupOVPack`, возвращает HTTP `200 OK` и записывает событие `openviking.backup` (`audience=team`) в `audit_events`

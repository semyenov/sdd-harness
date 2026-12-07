---
wave: 1
owned_paths:
  - internal/store
  - internal/api/team_page.go
  - internal/api/actors_api.go
  - internal/api/sse_hub.go
  - internal/api/page_templates.go
  - internal/api/server.go
  - internal/api/auth_session.go
  - internal/api/reliability_recovery.go
  - internal/api/templates/team.html
  - internal/api/actor_access_lifecycle_test.go
  - internal/api/workflow_decision_test.go
---
# Proposal: actor-access-lifecycle

## Why

В текущей реализации `control-plane` управление участниками команды (`actors`) имеет критические эксплуатационные и безопасностные ограничения:

1. **Потеря изменений при рестарте (`seedBootstrap`):** `UpsertActor` выполняет `INSERT ... ON CONFLICT (id) DO UPDATE`, поэтому каждый перезапуск `control-plane` с переменной `BOOTSTRAP_ACTORS` откатывает сделанные в рантайме смены ролей, деактивации и ротации токенов обратно к стартовым значениям.
2. **Отсутствие рантаймового жизненного цикла акторов:** нельзя создать нового участника, сменить роль (`admin`/`member`/`viewer`), деактивировать/активировать учетную запись или ротировать токен без ручного доступа к БД и перезапуска сервера.
3. **Риск блокировки последнего администратора и остаточных сессий:** отсутствует сериализованная защита от понижения или деактивации последнего активного `admin`, а деактивация или ротация токена не отзывают атомарно серверные `web_sessions` и не разрывают уже открытые SSE-потоки `/api/v1/events`.
4. **Отсутствие UI управления командой:** в браузерном интерфейсе `control-plane` нет страницы `/team` для просмотра состава команды, управления доступом администратором и безопасного одноразового показа нового токена.

## What Changes

Изменение расширяет существующую capability `team-context-hub` (`specs/team-context-hub/spec.md`), без пересечений с `action-pages` и без изменения `internal/api/inbox_page.go` / `internal/api/inbox_triage_test.go`:

- **Безопасный bootstrap (`ON CONFLICT DO NOTHING`):** перевод `UpsertActor` (PostgreSQL `sqlc` + `MemoryStore`) в режим вставки только отсутствующих акторов (`ON CONFLICT (id) DO NOTHING`), сохраняющий в рантайме изменения ролей, статуса `active` и `token_hash` при перезапуске `control-plane` без изменения `cmd/control-plane/main.go`.
- **Слой хранилища и защита последнего активного admin:** добавление в `store.Repository` (`PGStore` и `MemoryStore`) методов `ListAllActors`, `CreateActor`, `UpdateActorRole`, `SetActorActive`, `RotateActorToken`, генератора высокоэнтропийных токенов (`crypto/rand`, хранение только `SHA-256`) и сериализованной защиты `ErrLastActiveAdmin` (`pg_advisory_xact_lock` + `FOR UPDATE` в PostgreSQL, `sync.RWMutex` в `MemoryStore`), а также атомарного удаления `web_sessions` в той же транзакции при деактивации и ротации токена.
- **Немедленный отзыв активных SSE-потоков:** добавление in-memory реестра активных SSE-подключений (`sseActorHub`) с методом `DisconnectActor(actorID)`, подключенного к `GET /api/v1/events` с проверкой учетных данных после регистрации (исключение race window) и мгновенным разрывом потоков при деактивации или ротации токена.
- **Административный HTTP API (`internal/api/actors_api.go`):** Huma v2 JSON-эндпоинты `GET /api/v1/actors` (с опциональным `?include_inactive=true`, без раскрытия `token_hash`), `POST /api/v1/actors`, `PATCH /api/v1/actors/{id}/role`, `POST /api/v1/actors/{id}/deactivate`, `POST /api/v1/actors/{id}/activate`, `POST /api/v1/actors/{id}/rotate-token` со строгим RBAC (`admin` + `human` executor на мутациях, `403` для остальных), `Cache-Control: no-store`, `409 Conflict` при нарушении инварианта последнего активного `admin` и санитизированным аудитом (`audit_events` без сырых токенов и хешей).
- **Чисто Go SSR-страница `/team` (`internal/api/team_page.go`, `internal/api/templates/team.html`, ссылка в `internal/api/page_templates.go`):** справочник всех участников команды для аутентифицированных пользователей, админские формы управления доступом (cookie-сессия + CSRF + `actionPageCSP` + `Cache-Control: no-store`) и одноразовый баннер показа нового plaintext-токена строго в немедленном POST-ответе с `hx-history="false"`.
- **Автоматизированные тесты:** контрактные и конкурентные тесты `internal/store/` (`MemoryStore` + `PGStore`) и HTTP/SSE/HTML-тесты в `internal/api/actor_access_lifecycle_test.go`.

## Boundaries & Constraints

- **Always:**
  - Сохранять инвариант чистого Go (`go 1.26+`, единый `go.mod`, без Node.js/Python/SPA) и Huma v2 OpenAPI 3.1 для `/api/v1/...`.
  - Хранить в БД только `SHA-256` хеши токенов; отдавать plaintext-токен ровно один раз в ответе `create` / `rotate-token` с `Cache-Control: no-store`.
  - Не логировать сырые токены, хеши токенов или cookie в логах, ошибках и `audit_events`.
  - Обеспечивать строгий паритет поведения между `PGStore` и `MemoryStore`.
- **Ask First:**
  - Любые изменения схемы БД (новая миграция не требуется -- существующие таблицы `actors` и `web_sessions` уже содержат необходимые колонки и индексы).
  - Расширение скоупа на файлы других параллельных треков (`internal/api/inbox_page.go`, `internal/api/inbox_triage_test.go`, `cmd/control-plane/main.go`).
- **Never:**
  - Не модифицировать `internal/api/inbox_page.go`, `internal/api/inbox_triage_test.go` или `openspec/specs/action-pages/`.
  - Не сохранять plaintext-токен в БД, серверных сессиях, cookie, URL query-параметрах или истории браузера/HTMX.
  - Не допускать состояния с нулем активных администраторов (`admin`) даже при конкурентных запросах.

## Non-Goals

- Самостоятельная регистрация пользователей, внешняя OIDC/SSO/LDAP-федерация и сброс пароля по email.
- Удаление (`DELETE`) записей `actors` из БД (историческая целостность ссылок `tasks`, `proposals`, `admissions`, `audit_events` сохраняется через `active = FALSE`).
- Рефакторинг `internal/api/inbox_page.go` (выполняется в параллельном треке `api-page-modules-split`).

## Approval Status

- Статус: Ожидает утверждения плана (CHECKPOINT 1).
- Пересечения с другими изменениями: используется capability `team-context-hub`; пересечений с `action-pages` и файлами `api-page-modules-split` нет.

# Tasks: actor-access-lifecycle

## Phase 1: Store Layer & Safe Bootstrap

- [x] **1.1 Safe bootstrap (`ON CONFLICT DO NOTHING`)**
  - Обновить `UpsertActor` в `internal/store/queries/actors.sql` и `internal/store/dbgen/actors.sql.go` на `INSERT ... ON CONFLICT (id) DO NOTHING`.
  - Обновить `MemoryStore.UpsertActor` в `internal/store/memory.go`, чтобы существующий актор не перезаписывался.
  - Проверка: `go test -race ./internal/store -run TestActorBootstrapPreservesRuntimeState`

- [x] **1.2 Жизненный цикл акторов, защита последнего активного admin и транзакционный отзыв сессий**
  - Создать `internal/store/actors.go` (sentinel-ошибки `ErrLastActiveAdmin`, `ErrActorAlreadyExists`, `ErrInvalidActor`, валидация `id`/`name`/`role`, `GenerateActorToken()` на `crypto/rand` + `SHA-256`).
  - Расширить `store.Repository` в `internal/store/interface.go` методами `ListAllActors`, `CreateActor`, `UpdateActorRole`, `SetActorActive`, `RotateActorToken`.
  - Реализовать методы в `internal/store/actors_postgres.go` (`pg_advisory_xact_lock` + `FOR UPDATE`, атомарный `DELETE FROM web_sessions` при деактивации и ротации) и паритетно в `internal/store/actors_memory.go`.
  - Проверка: `go test -race ./internal/store/...`

## Phase 2: SSE Revocation Hub & Admin HTTP API

- [x] **2.1 Реестр активных SSE-потоков и немедленный разрыв (`DisconnectActor`)**
  - Реализовать `sseActorHub` в `internal/api/sse_hub.go` и подключить его в `internal/api/server.go` и `internal/api/reliability_recovery.go` (`GET /api/v1/events`) с пост-регистрационной перепроверкой учетных данных для исключения race window.
  - Проверка: `go test -race ./internal/api -run TestActorDeactivationAndRotationRevokeSessionsAndSSE`

- [x] **2.2 Административный Huma v2 JSON API (`/api/v1/actors*`) и санитизированный аудит**
  - Реализовать в `internal/api/actors_api.go` маршруты `GET /api/v1/actors` (с `?include_inactive=true`), `POST /api/v1/actors`, `PATCH /api/v1/actors/{id}/role`, `POST /api/v1/actors/{id}/deactivate`, `POST /api/v1/actors/{id}/activate`, `POST /api/v1/actors/{id}/rotate-token` с RBAC (`admin` + `requireHumanExecutor`), `Cache-Control: no-store`, маппингом `ErrLastActiveAdmin` -> `409 Conflict` и санитизированной записью `audit_events` без токенов и хешей.
  - Убрать дублирующую регистрацию `GET /api/v1/actors` из `internal/api/auth_session.go` и подключить `registerActorLifecycleRoutes` в `internal/api/server.go`.
  - Проверка: `go test -race ./internal/api -run TestActorLifecycleAPI`

## Phase 3: Pure Go SSR `/team` Page

- [x] **3.1 Страница `/team`, шаблоны и пункт навигации**
  - Создать `internal/api/team_page.go` и `internal/api/templates/team.html` (справочник активных и деактивированных участников для всех аутентифицированных; админские формы создания, смены роли, активации/деактивации и ротации с cookie + CSRF; одноразовый баннер показа plaintext-токена строго в POST-ответе с `hx-history="false"`, `Cache-Control: no-store`, `actionPageCSP`).
  - Добавить `teamPageTmpl` и ссылку `Команда` (`/team`) в `internal/api/page_templates.go`, зарегистрировать маршруты `/team` в `internal/api/server.go`.
  - Проверка: `go test -race ./internal/api -run TestTeamPage`

## Phase 4: Automated Verification

- [x] **4.1 Полное тестовое покрытие всех сценариев OpenSpec и регрессионный прогон**
  - Удалить пустой scaffold-каталог `openspec/changes/actor-access-lifecycle/specs/actor-access-lifecycle/` после перехода в `phase=implement` (оставить только `specs/team-context-hub/spec.md`).
  - Добавить контрактные и конкурентные тесты в `internal/store/actors_test.go` и `internal/store/actors_pg_test.go`.
  - Добавить сквозные тесты в `internal/api/actor_access_lifecycle_test.go`, покрывающие каждый `Scenario:` из `specs/team-context-hub/spec.md` (safe bootstrap, CRUD + смена роли, 409 last-active-admin включая параллельную гонку, ротация токена + одноразовый показ + `401` на старый токен, деактивация с отзывом `web_sessions` и немедленным закрытием SSE, `403` для не-админов и агентов, аудит без секретов и хешей, SSR `/team` с CSRF и `hx-history="false"`).
  - Проверка: `go vet ./... && go test -race ./... && bin/ctx agent spec validate --dir . --change actor-access-lifecycle`

# Capability: team-context-hub

## REMOVED Requirements

### Requirement: Read-only проводник OpenViking (дерево и слои L0/L1/L2) с деградацией на PostgreSQL
`control-plane` MUST NOT предоставлять legacy Web SPA эндпоинты `GET /api/v1/context/tree`, `GET /api/v1/context/node` и `GET /api/v1/context/skills`, а пакет `internal/openviking` MUST NOT содержать неиспользуемый интерфейс `Browser` (`Tree`/`List`/`ReadLayer`); для валидации `pinned_uris` сохраняется только `ValidateResourceURI`.

#### Scenario: Legacy маршруты проводника контекста возвращают 404
- **GIVEN** `control-plane` запущен после очистки legacy Web SPA API
- **WHEN** клиент запрашивает `GET /api/v1/context/tree`, `GET /api/v1/context/node` или `GET /api/v1/context/skills`
- **THEN** сервер возвращает `404 Not Found`, при этом `openviking.ValidateResourceURI` и `GET /api/v1/actors` продолжают работать.

## MODIFIED Requirements

### Requirement: Эндпоинты чтения для admissions и редактированной телеметрии аудита хуков
`control-plane` SHALL предоставлять аутентифицированные эндпоинты чтения `GET /api/v1/admissions` и `GET /api/v1/audit` с явным полем `audience` (`team` или `restricted`) в `audit_events` и фильтрацией ACL на уровне SQL/store ДО `LIMIT`. Актор без роли `admin` MUST видеть только события с `audience = 'team'` и собственные `restricted` события (`actor_id = viewer_actor_id`), а `EnforceACL` при пустом `ViewerActorID` MUST работать в режиме fail-closed. `GET /api/v1/audit` MUST NOT зависеть от строкового поиска `audience=restricted` в поле `reason`.

#### Scenario: SQL ACL на audit_events скрывает чужие restricted-события до LIMIT
- **GIVEN** в `audit_events` записано более 200 новых событий с `audience = 'restricted'` другого актора и 1 более старое событие с `audience = 'team'` или принадлежащее `dev-1`
- **WHEN** `dev-1` (роль `member`) вызывает `GET /api/v1/audit?limit=10`, а `admin` вызывает `GET /api/v1/audit?limit=10`
- **THEN** `dev-1` получает свое видимое событие без утечки чужих `restricted` записей, а `admin` видит все события; при `EnforceACL=true` и пустом `ViewerActorID` чужие `restricted` записи не возвращаются.

## ADDED Requirements

### Requirement: Единый интерфейс store.Repository с обязательной поддержкой ReliabilityRepository
`store.Repository` SHALL встраивать `ReliabilityRepository` как обязательную часть контракта хранилища (реализованную и в `PGStore`, и в `MemoryStore`). `control-plane`, синхронизаторы источников и фоновые воркеры MUST всегда использовать надежные пути (`CommitSourceVersion`, `audit.v1`, `recovery.v1` SSE) без мертвых fallback-веток на legacy `UpsertMaterial`, legacy `POST /api/v1/audit/batch` или неверсионированный SSE-поток.

#### Scenario: Все маршруты надежности активны без fallback-веток
- **GIVEN** `control-plane` запущен поверх любого валидного `store.Repository` (`MemoryStore` или `PGStore`)
- **WHEN** клиент обращается к `GET /api/v1/events` (`Recovery-Version: recovery.v1`), `POST /api/v1/audit/batch` (`audit.v1`) и утверждению предложения через `CommitSourceVersion`
- **THEN** все операции выполняются через единый надежный путь без 501-заглушек и без устаревших fallback-обработчиков.

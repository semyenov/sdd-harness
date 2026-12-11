# Delta Specification: tasks-and-agent-mail

## ADDED Requirements

### Requirement: Многосторонние связи задач со спецификациями (`task_spec_links`) и привязка `admissions.task_id`
Хранилище (`PGStore` на PostgreSQL 17 и `MemoryStore` с полным паритетом) SHALL поддерживать таблицу `task_spec_links` (`id UUID PK`, `task_id UUID NOT NULL REFERENCES tasks(id) ON DELETE CASCADE`, `spec_id TEXT NOT NULL REFERENCES specs(id) ON DELETE CASCADE`, `spec_revision INT NOT NULL DEFAULT 0`, `spec_sha256 TEXT NOT NULL DEFAULT ''`, `requirement_refs JSONB NOT NULL DEFAULT '[]'::jsonb`, `scenario_ids JSONB NOT NULL DEFAULT '[]'::jsonb`, `link_role TEXT NOT NULL DEFAULT 'implements'` в `implements|verifies|documents|refines`, `created_at`, `updated_at`, `UNIQUE (task_id, spec_id)` и индексы по `task_id` и `spec_id`) и опциональную колонку `admissions.task_id UUID REFERENCES tasks(id) ON DELETE SET NULL` с частичным индексом `idx_admissions_task_id`. Интерфейс `Repository` MUST предоставлять операции `UpsertTaskSpecLink`, `DeleteTaskSpecLink`, `ListTaskSpecLinks`, `ListSpecTaskLinks` и `ListTaskAdmissions`, а `contracts.Admission` MUST включать опциональное поле `task_id`. Файл каталога `internal/store/schema/schema.sql` MUST быть синхронизирован с примененными миграциями (`tasks.source_proposal_id`, `sources`/`materials`/`specs.(project_id, repo_id, trust_level)`, `adrs.(valid_from, valid_until, superseded_by)`, `task_spec_links`, `admissions.task_id`).

#### Scenario: Идемпотентный upsert `task_spec_links`, каскадное удаление и выборка `ListTaskAdmissions` в PostgreSQL 17
- **GIVEN** в изолированной схеме PostgreSQL 17 применены все миграции, созданы задачи `T1`, `T2` и спецификации `S1`, `S2`
- **WHEN** `T1` связывается с `S1` и `S2` через `UpsertTaskSpecLink` (с повторным обновлением пары `(T1, S1)`), `T2` связывается с `S1`, и записываются два `Admission`: `A1` с `task_id = T1` и `A2` с `task_id = T2`
- **THEN** `ListTaskSpecLinks(T1)` возвращает ровно две связи (`S1`, `S2`) без дублей, `ListSpecTaskLinks(S1)` возвращает `T1` и `T2`, а `ListTaskAdmissions(T1)` возвращает только `A1`
- **AND** попытка создать связь с несуществующим `spec_id` отклоняется с `store.ErrNotFound`, а удаление `T1` каскадно удаляет его строки в `task_spec_links` и обнуляет `admissions.task_id` в `A1`

### Requirement: Инвариант обязательной связи новой задачи со спецификацией или идемпотентным черновиком
При создании командной задачи через `POST /api/v1/tasks` (включая CLI и подзадачи) либо при автоматическом разрешении утвержденного предложения вида `spec_delta` или `decision` (`approveProposalCore`) система MUST гарантировать наличие как минимум одной явной записи в `task_spec_links` с момента создания задачи. Если передан `spec_id` (или пара `(repo_name, spec_slug)`), система MUST проверить существование спецификации (fail-closed `404 Not Found` при отсутствии) и зафиксировать ее текущие `(spec_revision, spec_sha256)`, `requirement_refs` и `scenario_ids`. Если спецификация не указана, `TaskTraceabilityService` MUST атомарно и идемпотентно создать содержательный черновик спецификации (`status = draft`) с разделами цели (`## Goal`) и ожидаемого результата (`## Expected Outcome`) после fail-closed проверки на секреты и маскирования PII, привязать его к `tasks.spec_id` и записать связь в `task_spec_links`. Повторное утверждение того же исходного предложения (или повторный запрос создания с тем же `idempotency_key`) MUST возвращать ту же пару `(task, draft spec)` без создания дубликатов задач, черновиков или связей.

#### Scenario: Создание задачи без `spec_id` атомарно создает содержательный черновик спецификации
- **GIVEN** аутентифицированный участник `member` и активный сканер секретов
- **WHEN** участник отправляет `POST /api/v1/tasks` с заголовком, целью и ожидаемым результатом без указания `spec_id`
- **THEN** сервер отвечает `200 OK`, созданная задача имеет непустые `spec_id` и `spec_slug` с `revision = 1`, в реестре спецификаций существует черновик (`status = draft`) с целью и ожидаемым результатом, а `GET /api/v1/tasks/{id}/spec-links` возвращает ровно одну связь с `missing_spec_link = false`

#### Scenario: Повторное утверждение предложения не дублирует задачу и черновик спецификации
- **GIVEN** ожидающее предложение `P1` вида `decision` без заранее указанного `spec_id` и `task_uuid`
- **WHEN** администратор утверждает `P1` через `POST /api/v1/proposals/{P1}/approve` с `expected_sha256`, а затем повторно отправляет тот же запрос утверждения
- **THEN** оба вызова завершаются с `200 OK` и возвращают один и тот же `task_uuid`
- **AND** в хранилище существует ровно одна задача с `source_proposal_id = P1`, ровно один связанный черновик спецификации `draft` и ровно одна запись в `task_spec_links`

#### Scenario: Отказ fail-closed при обнаружении секрета в данных черновика спецификации
- **GIVEN** аутентифицированный участник `member` и запрос создания задачи без `spec_id`, содержащий фрагмент секрета, детектируемый сканером `security.Scanner`
- **WHEN** участник отправляет `POST /api/v1/tasks`
- **THEN** сервер отклоняет запрос с `422 Unprocessable Entity`, не создает черновик спецификации и задачу и записывает отредактированное событие аудита без сырого секрета

### Requirement: Явный пробел и неавтоматические подсказки для legacy-задач без связи со спецификацией
Для уже существующих (legacy) задач, не имеющих ни одной достоверной записи в `task_spec_links` (и без валидного `spec_id`), эндпоинты `GET /api/v1/tasks/{id}/spec-links` и `GET /api/v1/tasks/{id}/traceability` MUST явно возвращать признак пробела `missing_spec_link: true` и список кандидатов `suggestions` по совпадению заголовка или `slug` спецификаций с `match_reason: "title_suggestion"`. Система MUST NEVER автоматически сохранять или привязывать `suggestions` к задаче. Ручная привязка legacy-задачи MUST выполняться только явным вызовом `POST /api/v1/tasks/{id}/spec-links` от имени роли `member` или `admin`, после чего `missing_spec_link` становится `false`.

#### Scenario: Legacy-задача показывает `missing_spec_link: true` и `suggestions` без автопривязки, затем связывается вручную
- **GIVEN** в хранилище существует legacy-задача `T_legacy` с заголовком `"OAuth token refresh"`, пустым `spec_id` и без записей в `task_spec_links`, а также спецификация `S_oauth` с заголовком `"OAuth Token Refresh Contract"`
- **WHEN** пользователь вызывает `GET /api/v1/tasks/{T_legacy}/traceability`
- **THEN** ответ содержит `missing_spec_link: true`, пустой `spec_links: []` и `S_oauth` в массиве `suggestions` с `match_reason: "title_suggestion"`, а таблица `task_spec_links` остается пустой
- **WHEN** участник `member` явно вызывает `POST /api/v1/tasks/{T_legacy}/spec-links` с `spec_id = S_oauth.id` и `scenario_ids = ["auth/refresh-rotation"]`
- **THEN** повторный `GET /api/v1/tasks/{T_legacy}/traceability` возвращает `missing_spec_link: false`, зафиксированные `spec_revision` и `spec_sha256` и пустой список `suggestions`

### Requirement: REST API двусторонней трассируемости задач и спецификаций с изоляцией одинаковых `slug` по репозиториям
`control-plane` SHALL предоставлять через Huma v2 (зарегистрированные внутри `registerTaskRoutes` в `internal/api/tasks.go`) эндпоинты `GET/POST /api/v1/tasks/{id}/spec-links`, `DELETE /api/v1/tasks/{id}/spec-links/{spec_id}`, `GET /api/v1/tasks/{id}/traceability` и `GET /api/v1/specs/{slug}/traceability` (с опциональным query-параметром `repo`). Из задачи (`GET /api/v1/tasks/{id}/traceability`) MUST быть видны все связанные спецификации с репозиторием, зафиксированной и текущей ревизией (`revision_drifted`), требованиями, статусом каждого сценария на текущей ревизии, историческими проверками прошлых ревизий и связанными коммитами/`admissions`. Из спецификации (`GET /api/v1/specs/{slug}/traceability?repo=<repo>`) MUST быть видны все связанные задачи, статус каждого сценария на текущей ревизии, пробелы без подтверждения (`unverified_scenarios`), исторические проверки прошлых ревизий и коммиты/`admissions`. При совпадении `slug` в двух разных репозиториях запрос с `?repo=<repo>` MUST возвращать трассируемость строго указанного репозитория, а запрос без `repo` при неоднозначном совпадении MUST возвращать `409 Conflict`. Операции записи (`POST`/`DELETE`) MUST быть запрещены для роли `viewer` (`403 Forbidden`).

#### Scenario: Двусторонняя навигация для двух репозиториев с одинаковым `slug` (`a96229cf`)
- **GIVEN** два репозитория `org/repo-alpha` и `org/repo-beta` содержат спецификации с одинаковым `slug = "cross-project-links"` (`S_alpha` rev 1 и `S_beta` rev 1), задача `T1` связана с `S_alpha` (сценарий `"links/same-slug-isolation"`, требование `"REQ-LINKS-1"`), задача `T2` также связана с `S_alpha`, и для `T1` записаны проверка сценария и `Admission` с `commit_sha = "c0ffee123456"`
- **WHEN** клиент запрашивает `GET /api/v1/tasks/{T1}/traceability`, затем `GET /api/v1/specs/cross-project-links/traceability?repo=org/repo-alpha` и `GET /api/v1/specs/cross-project-links/traceability` (без `repo`)
- **THEN** из `T1` видны точная ревизия и `spec_sha256` спецификации `S_alpha` (репозиторий `org/repo-alpha`), подтвержденный сценарий `"links/same-slug-isolation"` и коммит `"c0ffee123456"`
- **AND** обратный запрос с `?repo=org/repo-alpha` возвращает обе задачи `T1` и `T2`, статус сценария `"links/same-slug-isolation"` как `passing` и коммит `"c0ffee123456"`, не смешивая данные `org/repo-beta`, а неоднозначный запрос без `repo` возвращает `409 Conflict`

#### Scenario: Роль `viewer` может читать трассируемость, но получает `403 Forbidden` на изменение связей
- **GIVEN** существующая задача `T1` и аутентифицированный участник с ролью `viewer`
- **WHEN** `viewer` вызывает `GET /api/v1/tasks/{T1}/traceability` и затем `POST /api/v1/tasks/{T1}/spec-links`
- **THEN** `GET` возвращает `200 OK`, а `POST` отклоняется с `403 Forbidden`

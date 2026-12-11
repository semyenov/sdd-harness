# Delta Specification: openspec-governance

## ADDED Requirements

### Requirement: Синхронизация доказательств сценариев с привязкой к `(spec_revision, spec_sha256)` поверх `task_assignments`
`control-plane` SHALL предоставлять эндпоинт `POST /api/v1/tasks/{id}/scenario-evidence` (доступный ролям `member` и `admin`; `403 Forbidden` для `viewer`) и сервисный метод `TaskTraceabilityService.RecordScenarioEvidence`, переиспользующие таблицу `task_assignments(task_id, requirement_ref, coverage_json)` и контракт полей `tasks.json` (`scenario_id`, `evidence_hash`, `spec_sha256`, `spec_revision`, `status` в `passing|failing|pending`, опционально `requirement_ref`, `commit_sha`, `admission_id`, `note`). Каждая запись доказательства MUST проходить fail-closed сканирование секретов и маскирование PII (с возвратом `422 Unprocessable Entity` при наличии секрета и `503 Service Unavailable` при недоступном сканере), сохранять `actor_id` и метку времени `verified_at`, фиксировать отредактированное событие аудита без сырого текста и сохранять полную историю подтверждений по всем `(spec_revision, spec_sha256)` без затирания предыдущих ревизий.

#### Scenario: Запись подтверждения сценария фиксирует `evidence_hash`, `spec_revision`, `spec_sha256` и `commit_sha`
- **GIVEN** задача `T1` связана со спецификацией `S1` (ревизия `1`, `current_sha256 = "sha_v1"`) по сценарию `"governance/revision-evidence"`
- **WHEN** участник `member` отправляет `POST /api/v1/tasks/{T1}/scenario-evidence` с `scenario_id = "governance/revision-evidence"`, `status = "passing"`, `evidence_hash = "evhash001"`, `spec_revision = 1`, `spec_sha256 = "sha_v1"` и `commit_sha = "abc1234"`
- **THEN** сервер отвечает `200 OK` с сохраненной записью доказательства в `task_assignments.coverage_json`
- **AND** `GET /api/v1/tasks/{T1}/traceability` и `GET /api/v1/specs/{S1.slug}/traceability` отображают сценарий `"governance/revision-evidence"` со статусом `passing`, `evidence_hash = "evhash001"` и `commit_sha = "abc1234"`

#### Scenario: Отклонение невалидного статуса, роли `viewer` или секрета в заметке доказательства
- **GIVEN** существующая задача `T1` и аутентифицированные участники `viewer` и `member`
- **WHEN** `viewer` отправляет `POST /api/v1/tasks/{T1}/scenario-evidence`, либо `member` отправляет пустой `evidence_hash` или неподдерживаемый `status = "unknown"`, либо заметку с фрагментом секрета, детектируемым сканером
- **THEN** запрос от `viewer` отклоняется с `403 Forbidden`, а невалидные поля или секрет отклоняются с `422 Unprocessable Entity` без записи в `task_assignments`

### Requirement: Непереносимость прошлых проверок сценариев при выпуске новой ревизии спецификации
При изменении `current_sha256` или увеличении `revision` спецификации старые подтверждения сценариев MUST NOT переноситься на новую ревизию. Все ранее записанные проверки MUST сохраняться в историческом массиве `historical_evidence` за их исходными `(spec_revision, spec_sha256)`, а в прямой (`GET /api/v1/tasks/{id}/traceability`) и обратной (`GET /api/v1/specs/{slug}/traceability`) проекциях для новой ревизии спецификации такой сценарий MUST отображаться со статусом `stale` (и попадать в `unverified_scenarios`), а привязанная запись `task_spec_links` MUST отмечать `revision_drifted: true`. Сценарий без единой проверки за всю историю MUST отображаться со статусом `unverified`. Только новая запись доказательства с актуальными `(spec_revision, spec_sha256)` MUST переводить текущий статус сценария обратно в `passing`.

#### Scenario: Выход новой ревизии спецификации оставляет старую проверку в истории и помечает текущую ревизию как `stale`
- **GIVEN** спецификация `S1` (ревизия `1`, `current_sha256 = "sha_v1"`) имеет связанную задачу `T1` и подтвержденный сценарий `"governance/check-v1"` со статусом `passing` и `evidence_hash = "ev_v1"` на `(rev=1, sha="sha_v1")`
- **WHEN** спецификация `S1` обновляется до ревизии `2` с новым `current_sha256 = "sha_v2"`, после чего запрашиваются `GET /api/v1/tasks/{T1}/traceability` и `GET /api/v1/specs/{S1.slug}/traceability`
- **THEN** в обеих проекциях `revision_drifted` равен `true`, текущий статус сценария `"governance/check-v1"` равен `stale` (не `passing`), сценарий присутствует в `unverified_scenarios`, а проверка `(rev=1, sha="sha_v1", evidence_hash="ev_v1")` сохранена в `historical_evidence`
- **WHEN** для `T1` записывается новое подтверждение сценария `"governance/check-v1"` с `spec_revision = 2`, `spec_sha256 = "sha_v2"` и `evidence_hash = "ev_v2"`
- **THEN** текущий статус сценария становится `passing` с `evidence_hash = "ev_v2"`, сценарий исчезает из `unverified_scenarios`, а историческая проверка `ev_v1` за ревизию `1` по-прежнему доступна в `historical_evidence`

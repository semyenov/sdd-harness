# Delta Spec: tasks-and-agent-mail

## ADDED Requirements

### Requirement: Три проверяемых факта завершения задачи и идемпотентный повтор индексации (`0e838558`)

Система MUST вычислять и привязывать к результату задачи три независимых проверяемых факта завершения поверх существующих портов `store.Repository` (без изменения схемы БД), указывая для каждого явный статус, целевой репозиторий, идентификатор версии (`commit_sha`, ревизию и `sha256` спецификации), источник подтверждения и санитизированную ошибку при ее наличии:
1. `git_commit` (`confirmed` | `missing`) -- факт наличия итогового коммита в целевой ветке (из структурированного отчета `ExecutionReport`, записи `admissions` или заметки треда);
2. `hub_spec_publication` (`confirmed` | `pending` | `failed` | `missing`) -- факт публикации конкретной ревизии и `sha256` спецификации задачи в CTX Hub (`specs`, `spec_revisions`, активный материал);
3. `search_index` (`confirmed` | `queued` | `pending` | `failed` | `not_applicable`) -- факт подтверждения индексации именно этой версии спецификации в OpenViking (`uri_ownership` и `publication_intents`).

Статус принятия работы (`acceptance_status`) MUST храниться и отображаться отдельно от доступности в поиске (`search_availability`). Переход `search_index` в статус `confirmed` MUST происходить исключительно при подтверждении точного `sha256` целевой версии спецификации в целевом репозитории (`URIOwnership.PublicationStatus == confirmed` и `ConfirmedSHA256 == target_sha256`); прием задания в очередь MUST отображаться как `queued` (не как `confirmed`), а запоздалое подтверждение предыдущей версии и успешная синхронизация другого репозитория MUST NOT закрывать ожидание.

Эндпоинт `POST /api/v1/tasks/{id}/sync-index` (доступный ролям `member` и `admin`, отклоняющий `viewer` с `403 Forbidden` и неавторизованных с `401 Unauthorized`) MUST использовать существующую синхронизацию источника (`deps.Enqueue` / `jobs.RunSourceSyncByName` или публикацию целевого материала через fail-closed сканер секретов), быть строго идемпотентным при повторных вызовах из новых сессий и MUST NOT создавать дублирующие коммиты, изменять статус/ревизию задачи или добавлять повторные отчеты о закрытии. Все три факта завершения MUST отображаться в `GET /api/v1/tasks/{id}/continuity`, в карточке задачи `/tasks/{id}` и в CLI (`ctx agent close`, `ctx agent finish`, `ctx agent team-task`).

#### Scenario: Завершение задачи при успешных Git и Hub и недоступном индексе, затем два идемпотентных повтора из новой сессии
- **GIVEN** задача `SDD-42` в репозитории `acme/payments` связана со спецификацией `payments-api` (`revision = 3`, `current_sha256 = "sha-v3"`), закрыта с коммитом `commit-aaa111` и одним отчетом `ExecutionReport`, а OpenViking временно недоступен (`URIOwnership` отсутствует или имеет `publication_status = degraded`)
- **WHEN** участник читает `GET /api/v1/tasks/{id}/continuity` (или открывает задачу в CLI `ctx agent close` / `ctx agent finish` / `ctx agent team-task`), а затем из новой сессии дважды вызывает `POST /api/v1/tasks/{id}/sync-index`
- **THEN** изначально возвращаются `acceptance_status = "accepted"`, `git_commit.status = "confirmed"` (`commit-aaa111`), `hub_spec_publication.status = "confirmed"` (`revision = 3`, `sha256 = "sha-v3"`) и `search_index.status` в `pending|failed` (`search_availability != "ready"`)
- **AND** оба повторных вызова `POST /api/v1/tasks/{id}/sync-index` сохраняют ровно один итоговый коммит `commit-aaa111` и ровно один отчет о закрытии в `task_messages`
- **AND** если индексатор принял задачу только в очередь, `search_index.status` равен `"queued"`, а не `"confirmed"`.

#### Scenario: Запоздалое подтверждение старой версии и синхронизация другого репозитория не закрывают ожидание индексации
- **GIVEN** задача `SDD-42` в репозитории `acme/payments` ожидает индексацию версии `sha-v3` спецификации `payments-api` (`search_index.status = "pending"`)
- **WHEN** в хранилище поступает подтверждение `URIOwnership` для предыдущей версии `confirmed_sha256 = "sha-v2"` той же спецификации, а также успешное подтверждение синхронизации другого репозитория `acme/billing` (`payments-api` с `confirmed_sha256 = "sha-v3"`)
- **THEN** `GET /api/v1/tasks/{id}/continuity` по-прежнему НЕ переводит `search_index.status` в `"confirmed"` (оставляя `pending` или `queued` с указанием устаревшего `indexed_sha256 = "sha-v2"`)
- **WHEN** подтверждается `URIOwnership` именно для URI спецификации `acme/payments/payments-api` с `confirmed_sha256 = "sha-v3"` и `publication_status = "confirmed"`
- **THEN** `search_index.status` переходит в `"confirmed"`, а `search_availability` становится `"ready"`.

### Requirement: Вычисляемая при чтении сводка продолжения задачи и актуального решения (`adea3ba4`)

Сервис `TaskContinuityService` (`internal/service/task_continuity_service.go`) и эндпоинт `GET /api/v1/tasks/{id}/continuity` MUST вычислять при чтении из существующих записей (`tasks`, `action_pages`/чекпоинты, `workflows`, `specs`/`spec_revisions`, `admissions`, `task_messages`, `task_handoffs`, `agent_leases`, `actors`) с соблюдением ACL единую сводку продолжения работы, одинаково отображаемую в `/tasks/{id}` и CLI (`ctx agent team-task`, `ctx agent close`, `ctx agent finish`), без изменения назначения исполнителя:
- определять текущий снимок (`current_snapshot`) и результат проверки (`verification`);
- определять, какое решение действует (`active_decision`) и какое стало историческим (`historical_decision`), со ссылкой на соответствующую страницу решения (`/pages/{id}` или `/reviews/{id}`);
- если после одобрения снимка `A` появился новый снимок `B`, объявлять `B` текущим снимком, показывать решение по `A` как историческое и указывать, что для `B` требуется ревью; при наличии открытой страницы для `B` ссылка следующего шага MUST вести именно на страницу для `B`;
- явно называть допустимый следующий шаг (`next_step`) и кто может его выполнить (`eligible_actors`);
- после завершения задачи (`status == done` или `archived`) заменять сводку ожидания на ссылку на итоговый коммит (`final_commit`);
- для старых задач без данных о снимке или подтверждений явно перечислять в `missing_confirmations[]`, какое именно подтверждение отсутствует, не подменяя его вымышленным статусом.

#### Scenario: После одобрения снимка A появился снимок B с открытой страницей ревью
- **GIVEN** по задаче `SDD-77` страница чекпоинта `P-A` получила одобрение для снимка `snap-A`, после чего появился новый снимок `snap-B` и открыта новая страница ревью `P-B` (`status = open`, `target_sha256 = "snap-B"`, получатель `reviewer-1`)
- **WHEN** исполнитель в новом сеансе открывает задачу по ключу через `GET /api/v1/tasks/{id}/continuity` и через CLI `ctx agent team-task open`
- **THEN** сводка называет `snap-B` текущим снимком (`current_snapshot`), помечает решение по `P-A` (`snap-A`) как историческое (`historical_decision`), не объявляет его действующим (`active_decision == nil`), указывает что для `snap-B` требуется ревью, включает `reviewer-1` в `eligible_actors`, и ссылка `next_step.action_url` ведет непосредственно на `/pages/{P-B}`.

#### Scenario: Завершение задачи переключает сводку на итоговый коммит, а старая задача без снимка сообщает об отсутствии подтверждения
- **GIVEN** завершенная задача `T-done` (`status = done`) с отчетом `ExecutionReport` (`commit_sha = "commit-bbb222"`) и историческая задача `T-legacy` (`status = in_review`) без записей `workflow`, `admissions`, `spec_id` и `target_sha256` на страницах действий
- **WHEN** авторизованный участник запрашивает `GET /api/v1/tasks/{T-done}/continuity` и `GET /api/v1/tasks/{T-legacy}/continuity`
- **THEN** для `T-done` сводка имеет `state = "completed"` и содержит ссылку и SHA итогового коммита `commit-bbb222` в `final_commit`
- **AND** для `T-legacy` сводка не фабрикует действующее решение и явно перечисляет отсутствующие подтверждения (`snapshot_ref`, `review_decision`, `verification_admission`) в `missing_confirmations`.

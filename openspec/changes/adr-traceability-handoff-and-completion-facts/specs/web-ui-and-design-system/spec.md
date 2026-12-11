# Delta Spec: web-ui-and-design-system

## ADDED Requirements

### Requirement: Отображение сводки продолжения (`adea3ba4`) и трех фактов завершения (`0e838558`) на `/tasks/{id}`

Страница задачи `/tasks/{id}` (и канонический маршрут `/<project>/tasks/<key>`) MUST рендерить в чистом Go SSR (`internal/api/thread_page_view.go`, `internal/api/views/thread.templ`) без inline-атрибутов `style=""` и с соблюдением строгого CSP и ACL два структурированных блока поверх данных `TaskContinuityService`:
1. **Сводка продолжения работы (`data-task-continuity="true"`):** показывает текущий снимок, действующее или историческое решение со ссылкой на страницу, результат проверки, допустимый следующий шаг со ссылкой на открытую страницу текущего снимка (либо итоговый коммит для завершенной задачи), список тех, кто может выполнить шаг, и явный перечень отсутствующих подтверждений для legacy-задач.
2. **Факты завершения (`data-completion-facts="true"`):** раздельно отображает статус принятия работы и статус доступности в поиске, а также три факта (`git_commit`, `hub_spec_publication`, `search_index`) с репозиторием, `commit_sha`, ревизией/`sha256` спецификации, источником подтверждения и известной ошибкой. Когда `search_index` ожидает или завершился ошибкой, для ролей `member` и `admin` в cookie-сессии MUST отображаться CSRF-защищенная форма идемпотентного повтора (`POST /tasks/{id}/sync-index`), скрытая для роли `viewer`.

#### Scenario: Карточка `/tasks/{id}` показывает смену снимка A->B и три факта завершения с разделением принятия и поиска
- **GIVEN** задача с одобренным историческим снимком `snap-A` (`P-A`), текущим снимком `snap-B` с открытой страницей `P-B`, а также завершенная задача с подтвержденными коммитом и спецификацией и ожидающей индексацией OpenViking
- **WHEN** авторизованный участник (`member` с cookie-сессией) и наблюдатель (`viewer`) открывают соответствующие `/tasks/{id}`
- **THEN** на странице задачи в ревью блок `data-task-continuity="true"` показывает `snap-B` как текущий, `P-A` как историческое решение и ссылку на `/pages/{P-B}` без inline `style=""`
- **AND** на странице завершенной задачи блок `data-completion-facts="true"` раздельно показывает принятие работы и ожидание индексации, выводит все 3 факта, и кнопка повтора `POST /tasks/{id}/sync-index` с `csrf_token` видна `member`, но отсутствует у `viewer`.

### Requirement: Кликабельные ссылки `affects_c4` и `ticket_key` в `/adrs/{id}` и сквозной вывод релевантных ADR на `/tasks/{id}`, `/specs/{slug}` и `/architecture`

SSR-страницы CTX Hub MUST обеспечивать двустороннюю навигацию между ADR, C1-C4 архитектурой, спецификациями и задачами без inline-атрибутов `style=""` и с экранированием всех ссылок и подписей:
- На `/adrs/{id}` (`internal/api/ui_adrs.go`, `internal/api/views/adrs.templ`) каждый разрешенный бейдж `affects_c4` MUST рендериться как кликабельная ссылка `<a>` на канонический URL репозитория, C2/C3-представления архитектуры или спецификации; разрешенный `ticket_key` MUST рендериться как кликабельная ссылка на задачу (`/tasks/{id}` или `/<project>/tasks/<key>`); неразрешенные ссылки MUST отображаться как обычные некликабельные бейджи.
- На `/tasks/{id}` (`internal/api/thread_page_view.go`, `internal/api/views/thread.templ`) MUST выводиться блок релевантных ADR (`data-task-adrs="true"`), сопоставленных по `ticket_key`, привязанной спецификации и репозиторию задачи, со ссылками на `/adrs/{id}`.
- На `/specs/{slug}` и `/<project>/<repo>/specs/<slug>` (`internal/api/specs_page.go`, `internal/api/views/spec_detail.templ`) MUST выводиться блок связанных ADR (`data-spec-adrs="true"`), затрагивающих эту спецификацию или связанные с ней C2/C3-элементы, со ссылками на `/adrs/{id}`.
- На `/architecture` и `/<project>/<repo>/architecture` (`internal/api/architecture_page.go`, `internal/api/views/architecture.templ`) MUST отображаться релевантные ADR (`data-arch-adrs="true"`) для репозиториев и C3-компонентов со ссылками на `/adrs/{id}`.

#### Scenario: Двусторонняя навигация между `/adrs/{id}`, `/tasks/{id}`, `/specs/{slug}` и `/architecture`
- **GIVEN** зарегистрирован репозиторий `acme/payments` (C2-контейнер `payments-api`, C3-компонент `api`, спецификация `payments-contract`), задача `SDD-90` (привязанная к `payments-contract` и `acme/payments`) и принятый ADR `ADR-12` с `ticket_key = "SDD-90"` и `affects_c4 = ["repo:acme/payments", "c2:acme/payments:payments-api", "c3:acme/payments:api", "spec:acme/payments:payments-contract", "unknown-ref"]`
- **WHEN** авторизованный пользователь открывает `/adrs/{ADR-12}`, `/tasks/{SDD-90}`, `/acme/payments/specs/payments-contract` и `/acme/payments/architecture`
- **THEN** на `/adrs/{ADR-12}` тикет `SDD-90` и все 4 разрешенных элемента `affects_c4` рендерятся как ссылки `<a>` на канонические URL задачи, архитектуры и спецификации, а `unknown-ref` остается обычным некликабельным бейджем
- **AND** на `/tasks/{SDD-90}`, `/acme/payments/specs/payments-contract` и `/acme/payments/architecture` отображается ссылка на `/adrs/{ADR-12}` без inline-атрибутов `style=""`.

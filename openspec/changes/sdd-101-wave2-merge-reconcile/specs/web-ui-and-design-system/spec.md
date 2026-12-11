# Delta Specification: web-ui-and-design-system

## ADDED Requirements

### Requirement: Совместимость иерархических URL и ревизий SDD-101 Wave 2 с C1-C4 навигацией и трассируемостью спецификаций
После слияния ветки `sdd-101-unified-urls-wave2` с `main` SSR-страницы спецификаций, архитектуры и канонических редиректов MUST одновременно сохранять все инварианты обеих веток без дублирования маршрутов chi и без регрессий безопасности:
- Страница спецификации (`SpecDetailPage`) на маршрутах `/<project>/<repo>/specs/{slug}`, `/<project>/<repo>/specs/{slug}/revisions/{rev}`, `/specs/{slug}` и `/specs/{slug}/revisions/{rev}` MUST одновременно отображать контекст источника и ревизии Волны 2 (`data-spec-repo-badge`, `data-spec-revision-badge`, `data-spec-revision-banner`, `data-spec-latest-link`, список ревизий в паспорте, отключение head-мутаций на исторической ревизии) и архитектурные/трассировочные связи из `main` (C2-контейнеры, C3-компоненты, репозитории-потребители и релевантные ADR).
- Страница архитектуры (`/architecture`, `/<project>/architecture`, `/<project>/<repo>/architecture`) MUST сохранять C1-C4 навигацию и переходы к спецификациям из `main`, при этом иерархические маршруты MUST применять явный scope из URL и MUST NOT читать или изменять cookie `ctx_repo`.
- Плоские маршруты (`/specs/{slug}`, `/specs/{slug}/revisions/{rev}`, `/tasks/{id_or_ticket}`, `/adrs/{id}`, `/proposals/{id}`, `/pages/{id}`, `/reviews/{id}`) MUST сохранять аутентификацию строго до чтения БД, редиректы `302 Found` с сохранением query-параметров, ACL-фильтрованную дизамбигуацию только среди доступных актору объектов и единый `404 Not Found` без existence oracle, а удаленные однобуквенные маршруты (`/t/{id}`, `/s/{slug}`, `/p/{id}`, `/r/{id}`) MUST возвращать `404 Not Found`.

#### Scenario: Карточка спецификации и исторической ревизии одновременно отображает контекст ревизии SDD-101 и связи C2/C3/consumers/ADR
- **GIVEN** авторизованный пользователь, зарегистрированный репозиторий `payments/ledger` с C2/C3-манифестом, зависимым репозиторием-потребителем и спецификацией `checkout-api` с ревизиями 1..3
- **WHEN** пользователь открывает `GET /payments/ledger/specs/checkout-api` и `GET /payments/ledger/specs/checkout-api/revisions/2`
- **THEN** обе страницы возвращают `200 OK` со строгим CSP, `Cache-Control: no-store` и без inline `style=""`, отображают бейджи `data-spec-repo-badge` и `data-spec-revision-badge` и связанные C2/C3/consumers/ADR блоки, а на `/revisions/2` рендерится неизменяемый снимок ревизии 2 с баннером `data-spec-revision-banner` и ссылкой `data-spec-latest-link` на `/payments/ledger/specs/checkout-api`.

#### Scenario: Иерархическая страница архитектуры сохраняет C1-C4 навигацию и изоляцию от ctx_repo
- **GIVEN** авторизованный пользователь с cookie `ctx_repo=core/gateway` и зарегистрированными проектами `payments` и `core` с C4-архитектурой
- **WHEN** пользователь открывает `GET /payments/architecture` и `GET /payments/ledger/architecture`
- **THEN** обе страницы возвращают `200 OK` с C1-C4 навигацией, отфильтрованной строго по URL (`payments` и `payments/ledger` соответственно), и не выставляют заголовок `Set-Cookie` для `ctx_repo`.

#### Scenario: Согласованный роутер сохраняет 302-редиректы, ACL-дизамбигуацию и отсутствие existence oracle без дубликатов маршрутов
- **GIVEN** собранный `api.NewRouter(deps)` с двумя одноименными активными спецификациями, одной отозванной спецификацией и ограниченной страницей действия
- **WHEN** авторизованный не-администратор запрашивает неоднозначный `/specs/{slug}`, защищенную `/pages/{id}`, несуществующую `/specs/missing` и удаленный `/t/some-task-id`
- **THEN** роутер инициализируется без конфликтов маршрутов, неоднозначный `/specs/{slug}` рендерит `200 OK` экран выбора только по доступным активным спецификациям, а недоступные, отозванные, отсутствующие и однобуквенные маршруты возвращают единый `404 Not Found` без `Location`-утечек.

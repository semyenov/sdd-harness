# Delta: web-ui-and-design-system

## ADDED Requirements

### Requirement: Единые канонические проектные и репозиторные URL CTX Hub
Веб-интерфейс CTX Hub MUST поддерживать единые канонические браузерные адреса на основе существующих имен проекта и репозитория без введения псевдонимов и повторения имени владельца Git:
- проектные адреса: `/<project>/tasks/<key>` и `/<project>/architecture`;
- репозиторные адреса: `/<project>/<repo>/architecture`, `/<project>/<repo>/specs/<slug>` и `/<project>/<repo>/specs/<slug>/revisions/<rev>`;
- глобальный каталог спецификаций без привязки к репозиторию (`repo_name == ""`) MUST сохранять однозначный адрес `/specs/<slug>`.

Глобальные разделы и системные маршруты (`/inbox`, `/tasks`, `/proposals`, `/specs`, `/agents`, `/architecture`, `/adrs`, `/events`, `/timeline`, `/team`, `/pages`, `/reviews`, `/handoffs`, `/ui`, `/api`, `/mcp`, `/health`, `/schemas`, `/openapi`, `/docs`, `/assets`, `/static`, `/downloads`, `/install.sh`, `/login`, `/logout`, а также удаленные короткие префиксы `t`, `s`, `p`, `r`) MUST оставаться в корне, а маршрутизатор MUST проверять зарезервированные корневые сегменты, чтобы имя `<project>` никогда не перехватывало системные или глобальные пути.

#### Scenario: Одноименные спецификации в двух репозиториях имеют разные канонические адреса
- **GIVEN** зарегистрированы два репозитория `alpha/service-a` и `alpha/service-b`, и в каждом существует спецификация с одинаковым slug `auth-flow`, но разным ID и содержимым
- **WHEN** авторизованный пользователь открывает список `/specs` и переходит к обеим спецификациям
- **THEN** спецификация из `alpha/service-a` имеет канонический адрес `/alpha/service-a/specs/auth-flow`, а спецификация из `alpha/service-b` -- `/alpha/service-b/specs/auth-flow`
- **AND** каждая карточка отображает собственный идентификатор спецификации, содержимое и репозиторий-владелец.

#### Scenario: Открытие закрепленной ревизии спецификации и fail-closed обработка недоступных ревизий
- **GIVEN** в репозитории `alpha/service-a` существует доступная спецификация `worktree-hygiene` с текущей ревизией `2`
- **WHEN** авторизованный пользователь запрашивает `GET /alpha/service-a/specs/worktree-hygiene/revisions/2`
- **THEN** сервер возвращает `200 OK`, отображает ревизию `2`, ID спецификации и канонический путь копирования `/alpha/service-a/specs/worktree-hygiene/revisions/2`
- **WHEN** пользователь запрашивает `GET /alpha/service-a/specs/worktree-hygiene/revisions/99` или `GET /alpha/service-a/specs/worktree-hygiene/revisions/abc`
- **THEN** сервер возвращает `404 Not Found` для недоступной ревизии `99` и `400 Bad Request` для некорректного значения `abc` без подмены содержимого другой ревизией.

#### Scenario: Общая задача нескольких репозиториев одного проекта открывается по единому проектному адресу
- **GIVEN** в проекте `alpha` зарегистрированы репозитории `alpha/service-a` и `alpha/service-b`, и задача `SDD-25` привязана к обоим репозиториям
- **WHEN** авторизованный пользователь открывает `GET /alpha/tasks/SDD-25` или переходит по старому адресу `GET /tasks/<task-uuid>`
- **THEN** `GET /tasks/<task-uuid>` возвращает `302 Found` с `Location: /alpha/tasks/SDD-25`
- **AND** `GET /alpha/tasks/SDD-25` возвращает `200 OK` с единой карточкой задачи `SDD-25`.

#### Scenario: Зарезервированные корневые пути не перехватываются проектной маршрутизацией
- **GIVEN** запущенный маршрутизатор `NewRouter` с подключенными каноническими маршрутами и проверкой коллизий `CheckCanonicalRouteCollisions`
- **WHEN** клиент запрашивает `/inbox`, `/api/v1/me`, `/mcp`, `/login`, `/t/some-id` или `/api/tasks/SDD-1`
- **THEN** глобальные и системные маршруты обрабатываются своими штатными обработчиками, `/t/some-id` и `/api/tasks/SDD-1` не перехватываются проектным маршрутом `/{project}/tasks/{key}`, а `CheckCanonicalRouteCollisions` обнаруживает репозиторий с конфликтующим именем проекта (например `inbox` или `api`).

### Requirement: Независимость прямых канонических ссылок от cookie ctx_repo и сохранение предпочтений пользователя
Прямые канонические адреса (`/<project>/<repo>/specs/<slug>`, `/<project>/<repo>/specs/<slug>/revisions/<rev>`, `/<project>/tasks/<key>`, `/<project>/architecture`, `/<project>/<repo>/architecture`) MUST определять целевой объект строго по URL-пути после аутентификации и проверки прав доступа, полностью игнорируя выбранный в браузере cookie `ctx_repo`. Открытие прямой канонической ссылки MUST NOT перезаписывать, очищать или устанавливать cookie `ctx_repo`, сохраняя пользовательские предпочтения для списков. В чистой сессии без авторизации запрос к канонической ссылке MUST возвращать форму входа `#login-form` строго до чтения данных из БД, а после входа открывать исходный документ.

#### Scenario: Прямая ссылка на спецификацию открывает исходный репозиторий при активном ctx_repo другого репозитория
- **GIVEN** в `alpha/service-a` и `beta/service-b` существуют спецификации с одинаковым slug `billing-core` и разными ID (`spec-a` и `spec-b`), а в браузере пользователя установлен cookie `ctx_repo=beta/service-b`
- **WHEN** пользователь запрашивает `GET /alpha/service-a/specs/billing-core` с cookie `ctx_repo=beta/service-b`
- **THEN** сервер возвращает `200 OK` с содержимым и идентификатором `spec-a` из `alpha/service-a`
- **AND** ответ не содержит заголовка `Set-Cookie` для `ctx_repo`, сохраняя выбранный пользователем фильтр списков `beta/service-b`.

#### Scenario: Чистый браузер сначала требует вход и после авторизации открывает целевую спецификацию
- **GIVEN** в `alpha/service-a` существует спецификация `billing-core` (`spec-a`)
- **WHEN** неавторизованный клиент без cookie запрашивает `GET /alpha/service-a/specs/billing-core`
- **THEN** сервер возвращает изолированную форму входа `#login-form` без раскрытия заголовка и содержимого спецификации
- **WHEN** тот же клиент выполняет вход (получая `sdd_session` без `ctx_repo`) и повторно запрашивает `GET /alpha/service-a/specs/billing-core`
- **THEN** сервер возвращает `200 OK` с документом `spec-a` из `alpha/service-a`.

### Requirement: Редирект старых URL, дисамбигуация и anti-oracle защита при недоступных объектах
Старые маршруты `/specs/{slug}` (включая UUID-идентификатор спецификации и опциональный `?repo=`) и `/tasks/{id}` MUST выполнять аутентификацию до чтения данных из БД и разрешать объект без опоры на cookie `ctx_repo`:
- при однозначном разрешении доступной репозиторной спецификации (по UUID, по `?repo=` или по единственному доступному совпадению `slug`) сервер MUST перенаправлять (`302 Found`) на канонический адрес `/<project>/<repo>/specs/<slug>`;
- при неоднозначном старом адресе `/specs/{slug}` (2 и более доступных документа в разных репозиториях) сервер MUST возвращать `200 OK` со страницей выбора (в `BaseLayout`, со строгим CSP и без inline `style=""`), содержащей исключительно доступные пользователю спецификации с указанием репозитория и канонической ссылки;
- при неизвестном идентификаторе или недоступном (отозванном/карантинном) документе сервер MUST возвращать общий ответ `404 Not Found` и MUST NOT раскрывать название спецификации, `slug` или репозиторий-владелец.

#### Scenario: Старая UUID-ссылка и однозначная ссылка /specs/{slug} перенаправляют на канонический адрес
- **GIVEN** в `alpha/service-a` существует доступная спецификация `orders-api` с устойчивым идентификатором `<spec-uuid>`
- **WHEN** авторизованный пользователь (в том числе с cookie `ctx_repo=beta/service-b`) запрашивает `GET /specs/<spec-uuid>` и `GET /specs/orders-api`
- **THEN** оба запроса возвращают `302 Found` с заголовком `Location: /alpha/service-a/specs/orders-api` без изменения cookie `ctx_repo`.

#### Scenario: Неоднозначный старый адрес /specs/{slug} предлагает выбор только среди доступных документов
- **GIVEN** спецификация со slug `shared-auth` существует в трех репозиториях: `alpha/service-a` (активный материал), `alpha/service-b` (активный материал) и `secret/internal-c` (отозванный/карантинный материал с заголовком `Confidential Title`)
- **WHEN** авторизованный пользователь запрашивает `GET /specs/shared-auth` без `?repo=`
- **THEN** сервер возвращает `200 OK` со страницей выбора, содержащей канонические ссылки `/alpha/service-a/specs/shared-auth` и `/alpha/service-b/specs/shared-auth`
- **AND** ответ не содержит упоминаний `secret/internal-c` или `Confidential Title`.

#### Scenario: Неизвестный ID и недоступная спецификация возвращают 404 без утечки метаданных
- **GIVEN** в репозитории `restricted/vault-svc` существует спецификация `vault-spec` (ID `<revoked-uuid>`, заголовок `Vault Internal Spec`) с отозванным исходным материалом
- **WHEN** авторизованный пользователь запрашивает `GET /specs/<revoked-uuid>`, `GET /restricted/vault-svc/specs/vault-spec` и `GET /specs/nonexistent-uuid`
- **THEN** все три запроса возвращают `404 Not Found` с общим сообщением об ошибке
- **AND** тела ответов не содержат ни `Vault Internal Spec`, ни `restricted/vault-svc`.

### Requirement: Отображение репозитория-владельца, связей C2/C3 и потребителей на странице спецификации
Детальная страница спецификации (`internal/api/specs_page.go`, `internal/api/views/spec_detail.templ`) MUST явно отображать:
- репозиторий-владелец со ссылкой на его каноническую страницу архитектуры `/<project>/<repo>/architecture`, устойчивый идентификатор спецификации и кнопку копирования канонического URL (`data-copy-url`);
- привязанные C2-контейнеры и C3-компоненты из `ArchitectureJSON` репозитория-владельца (по `exposes[]` контейнеров и `components[].specs[]`) со ссылками на каноническую страницу архитектуры с C3-фильтром;
- список потребляющих репозиториев из `repo_dependencies` (`ListRepoDependents`, отфильтрованный по `ContractSlug == spec.Slug`), включая `consumer_repo_id`, сокращенный `pinned_sha256`, статус дрифта (`Контракт устарел`) и ссылку на архитектуру потребителя.

#### Scenario: Детальная страница спецификации отображает владельца, C2/C3 и потребляющие репозитории
- **GIVEN** репозиторий `acme/payments-core` содержит `ArchitectureJSON` с C2-контейнером `payments-api` (`exposes: [payments-contract]`) и C3-компонентом `billing` (`container_id: payments-api`, `specs: [payments-contract]`), а репозиторий `acme/checkout-web` зависит от `(acme/payments-core, payments-contract)` с флагом `drifted = true`
- **WHEN** авторизованный пользователь открывает `GET /acme/payments-core/specs/payments-contract`
- **THEN** страница возвращает `200 OK` со строгим CSP без inline `style=""`
- **AND** отображает репозиторий-владелец `acme/payments-core`, кнопку копирования `data-copy-url="/acme/payments-core/specs/payments-contract"`, контейнер `payments-api`, C3-компонент `billing` и потребителя `acme/checkout-web` со статусом дрифта.

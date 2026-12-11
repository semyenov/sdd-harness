# Дельта-спецификация: web-ui-and-design-system

## ADDED Requirements

### Requirement: Единая каноническая навигация сайдбара, хлебных крошек и переключателя POST /ui/repo
Сайдбар (`internal/api/views/nav.templ`), хлебные крошки (`ContentHeader`) и обработчик переключения области видимости (`POST /ui/repo` в `internal/api/repo_scope.go`) MUST формировать ссылки разделов и цели перенаправления строго через канонические построители `internal/contracts` с учетом активного проекта или репозитория:
- при активном проекте (`project:<project>`) ссылки проектных разделов (`tasks`, `proposals`, `specs`, `adrs`, `agents`, `timeline`, `architecture`, `events`) MUST вести напрямую на `/<project>/<section>`;
- при активном репозитории (`<project>/<repo>`) ссылки репозиторных разделов (`tasks`, `proposals`, `specs`, `adrs`, `agents`, `architecture`, `events`) MUST вести напрямую на `/<project>/<repo>/<section>`, а ссылка проектного раздела `timeline` MUST вести на `/<project>/timeline`;
- глобальные разделы (`/inbox`, `/projects`, `/team`) MUST всегда оставаться в корне независимо от выбранного проекта или репозитория;
- при переключении проекта или репозитория через `POST /ui/repo` сервер MUST после проверки аутентификации и CSRF перенаправлять (`303 See Other`, `Cache-Control: no-store`) на канонический URL нового scope для текущего логического раздела (при переключении с детальной страницы -- на список соответствующего раздела в новом scope или `/inbox`, со снятием устаревшего `?repo=`), а невалидные или внешние значения `return_to` (схема, `//host`, `\`, управляющие символы) MUST отклоняться в режиме fail-closed с перенаправлением на `/inbox`.

#### Scenario: Сайдбар и хлебные крошки генерируют проектные, репозиторные и глобальные ссылки по активному scope
- **GIVEN** авторизованный пользователь и зарегистрированный репозиторий `payments/ledger` (`project_id = "payments"`, `repo_slug = "ledger"`)
- **WHEN** пользователь открывает `/payments/tasks` (проектный scope) и `/payments/ledger/specs` (репозиторный scope)
- **THEN** на `/payments/tasks` ссылки сайдбара ведут на `/payments/tasks`, `/payments/proposals`, `/payments/specs`, `/payments/adrs`, `/payments/agents`, `/payments/timeline`, `/payments/architecture`, на `/payments/ledger/specs` ссылки ведут на `/payments/ledger/tasks`, `/payments/ledger/specs`, `/payments/ledger/adrs`, `/payments/ledger/architecture` и `/payments/timeline`, а глобальные ссылки `/inbox`, `/projects` и `/team` на обеих страницах остаются в корне.

#### Scenario: Переключение проекта и репозитория в POST /ui/repo перенаправляет на канонический URL
- **GIVEN** авторизованный пользователь в cookie-сессии с валидным CSRF-токеном и зарегистрированным репозиторием `payments/ledger`
- **WHEN** пользователь отправляет `POST /ui/repo` с `return_to=/tasks?status=active` и `repo=project:payments`, затем с `return_to=/payments/tasks` и `repo=payments/ledger`, а затем с `return_to=/payments/ledger/tasks` и `repo=""`
- **THEN** ответы возвращают `303 See Other` с `Cache-Control: no-store` и заголовками `Location: /payments/tasks?status=active`, `Location: /payments/ledger/tasks` и `Location: /tasks` соответственно.

#### Scenario: Невалидный или внешний return_to в POST /ui/repo отклоняется без open-redirect
- **GIVEN** авторизованный пользователь в cookie-сессии с валидным CSRF-токеном
- **WHEN** клиент отправляет `POST /ui/repo` с `return_to=https://evil.example/phish`, `return_to=//evil.example/path` или `return_to=/tasks\r\nX-Injected: 1`
- **THEN** сервер не формирует внешний редирект и не допускает инъекцию заголовков, возвращая `303 See Other` на безопасный внутренний путь `/inbox` (или канонический внутренний путь выбранного scope).

### Requirement: Сквозные канонические ссылки карточек, списков, поиска, событий и единая кнопка data-copy-url
Все SSR-страницы, карточки списков, глобальный поиск Cmd+K (`internal/api/ui_search.go`), центр уведомлений (`internal/api/ui_notifications.go`), лента событий (`internal/api/events_page.go`), таймлайн (`internal/api/timeline_page.go`), тред задачи (`internal/api/thread_page_view.go`, `views/thread.templ`), страницы действий (`internal/api/action_pages_ssr.go`, `views/action_page.templ`), предложения (`internal/api/proposals_page.go`, `views/proposals.templ`), ADR (`internal/api/ui_adrs.go`, `views/adrs.templ`), согласования (`internal/api/review_page.go`, `views/review_page.templ`), агенты (`internal/api/agents_page.go`), входящие (`internal/api/inbox_page.go`, `internal/api/task_mail_inbox.go`) и архитектура (`internal/api/architecture_page.go`, `internal/api/architecture_svg.go`) MUST формировать все ссылки на задачи, спецификации (включая закрепленные ревизии), ADR, предложения, страницы согласования и ревью строго через канонические построители `internal/contracts`:
- задача, принадлежащая проекту `<project>` (включая многорепозиторную задачу), MUST получать единый проектный адрес `/<project>/tasks/<ticket_or_uuid>` во всех проектных, репозиторных и глобальных списках, поиске, ленте событий и ссылках из карточек;
- кнопка копирования ссылки (`data-copy-url`) MUST присутствовать на всех шести типах детальных карточек (`spec_detail`, `proposal_detail`, `thread`, `action_page`, `adr_detail` и `review`) и содержать точный канонический путь текущего объекта (включая `/revisions/{rev}` для закрепленной ревизии спецификации и `?snapshot=...` для снимка согласования);
- если у legacy-записи отсутствует `project_id` или `repo_slug`, генератор MUST безопасно использовать разрешенный глобальный fallback (`/specs/<slug>`, `/tasks/<id>`, `/pages/<id>`, `/proposals/<id>`, `/adrs/<id>`, `/reviews/<id>`) без паники и без формирования путей вида `//...`.

#### Scenario: Карточки списков, поиск Cmd+K, лента событий, тред и страницы действий используют единые канонические ссылки
- **GIVEN** авторизованный пользователь и проект `payments` с репозиториями `payments/ledger` и `payments/billing`, общей задачей `SDD-88`, спецификацией `checkout-api` (ревизия 2), платформенным ADR, сервисным ADR, предложением, страницей действия и событиями по ним
- **WHEN** пользователь открывает `/payments/ledger/tasks`, `/payments/billing/tasks`, `/payments/events`, `/payments/tasks/SDD-88`, `/payments/pages/<page-id>` и запрашивает `GET /api/v1/ui/search?q=checkout`
- **THEN** во всех ответах ссылки на задачу `SDD-88` указывают на `/payments/tasks/SDD-88`, ссылки на спецификацию и ее закрепленную ревизию указывают на `/payments/ledger/specs/checkout-api` и `/payments/ledger/specs/checkout-api/revisions/2`, ссылки на ADR, предложение и страницу действия указывают на `/payments/adrs/<id>`, `/payments/ledger/adrs/<id>`, `/payments/proposals/<id>` и `/payments/pages/<page-id>`, без inline `style=""` и со строгим CSP.

#### Scenario: Единая кнопка data-copy-url присутствует с каноническим адресом на всех шести детальных карточках
- **GIVEN** авторизованный пользователь и созданные в проекте `payments` (`payments/ledger`) задача `SDD-88`, спецификация `checkout-api` (head и ревизия 2), предложение, страница действия, сервисный ADR и страница согласования задачи `SDD-88`
- **WHEN** пользователь запрашивает все шесть детальных SSR-страниц (включая закрепленную ревизию спецификации)
- **THEN** каждая страница возвращает `200 OK` и содержит кнопку с `data-copy-url`, равным ее каноническому пути (`/payments/ledger/specs/checkout-api`, `/payments/ledger/specs/checkout-api/revisions/2`, `/payments/proposals/<prop-id>`, `/payments/tasks/SDD-88`, `/payments/pages/<page-id>`, `/payments/ledger/adrs/<adr-id>`, `/payments/reviews/SDD-88`).

#### Scenario: Legacy-сущности без project_id или repo_slug используют безопасный fallback без битых путей
- **GIVEN** в хранилище присутствуют legacy-задача без `project_key` и без привязанных репозиториев, legacy-предложение без `project_id` и глобальная спецификация с `repo_name = ""`
- **WHEN** сервер рендерит списки, поиск Cmd+K и детальные карточки для этих сущностей
- **THEN** генераторы не вызывают панику, не формируют путей с пустыми сегментами или префиксом `//`, и возвращают валидные разрешенные пути `/tasks/<task-id>`, `/proposals/<prop-id>` и `/specs/<slug>`.

### Requirement: Устойчивый клиентский JavaScript для SSE, горячих клавиш и палитры Cmd+K на иерархических URL
Контейнер `<main>` в `internal/api/views/layout.templ` (`mainStreamAttrs`) MUST выставлять атрибуты `data-page-kind`, `data-scope-prefix` (при активном проекте или репозитории) и `data-project-prefix` (при активном проекте), а модули в `internal/api/templates/ui/` MUST использовать эти атрибуты вместо хрупкого сравнения `window.location.pathname`:
- `30_sse_refresh.js` MUST определять целевой контейнер мягкого HTMX-обновления строго по `data-page-kind` (`inbox` -> `#inbox-list-wrap`, `timeline` -> `#timeline-list-wrap`, `events` -> `#events-list-wrap`, `tasks` -> `#tasks-list-wrap`, `agents` -> `#agents-list-wrap`, `proposals` -> `#proposals-list-wrap`, `task_detail` -> `#task-live-region`), чтобы мягкое обновление работало на `/<project>/tasks`, `/<project>/<repo>/tasks`, `/<project>/tasks/SDD-25` и других иерархических маршрутах;
- `describeSSEEvent` в `30_sse_refresh.js` MUST извлекать канонический относительный путь (`web_url`, `url_path`, `page_path` или `thread_path`) из payload события, проверять его через `isSafeCmdkHref` (отклоняя внешние origin, `//`, `\`, управляющие символы) и использовать безопасный fallback при отсутствии поля;
- `20_inbox_triage.js` (хоткеи `g t`, `g s`, `g p`, `g d`, `g a`, `g r`, `g e`, `g l`) и `10_cmdk.js` (навигация по разделам и сбор ссылок страницы) MUST учитывать валидный `data-scope-prefix` и `data-project-prefix` с актуального `<main>`, оставляя глобальные `g i` -> `/inbox`, `g m` -> `/team` и `/projects` в корне, и MUST в режиме fail-closed игнорировать любой некорректный `data-scope-prefix`.

#### Scenario: SSE soft-refresh работает по data-page-kind на проектных, репозиторных и детальных маршрутах
- **GIVEN** SSR-страницы `/payments/tasks`, `/payments/ledger/tasks` и `/payments/tasks/SDD-25` отрендерены с `data-page-kind="tasks"` и `data-page-kind="task_detail"` на `<main>` и загружен собранный `ui_enhance.js`
- **WHEN** проверяются `getSoftRefreshTarget` и поведение `30_sse_refresh.js` при поступлении SSE-события на иерархических путях
- **THEN** `30_sse_refresh.js` не содержит жестких проверок `window.location.pathname === "/tasks"` или `window.location.pathname.startsWith("/tasks/")`, а целевые селекторы `#tasks-list-wrap` и `#task-live-region` разрешаются по `data-page-kind` для всех иерархических и плоских URL.

#### Scenario: describeSSEEvent использует канонический путь из payload и отклоняет опасные URL
- **GIVEN** SSE-события `action_page.created` с `payload.web_url = "/payments/pages/p-1"`, `task_message.posted` с `payload.web_url = "/payments/tasks/SDD-25"`, а также вредоносное событие с `payload.web_url = "https://evil.example/x"` или `"//evil.example/x"`
- **WHEN** `describeSSEEvent` в `30_sse_refresh.js` разбирает каждое событие
- **THEN** для валидных событий возвращаются точные канонические ссылки `/payments/pages/p-1` и `/payments/tasks/SDD-25`, а для опасных `payload.web_url` значение отклоняется проверкой `isSafeCmdkHref` с безопасным внутренним fallback.

#### Scenario: Хоткеи g+буква и навигация Cmd+K учитывают data-scope-prefix и сохраняют глобальные разделы в корне
- **GIVEN** страница отрендерена на `/payments/ledger/specs` с `data-scope-prefix="/payments/ledger"` и `data-project-prefix="/payments"` на `<main>`
- **WHEN** пользователь нажимает хоткеи `g t`, `g d`, `g l`, `g i`, `g m` или открывает палитру Cmd+K
- **THEN** `g t` и Cmd+K ведут на `/payments/ledger/tasks`, `g d` ведет на `/payments/ledger/adrs`, `g l` ведет на `/payments/timeline`, а `g i` и `g m` всегда ведут в корень (`/inbox` и `/team`).

#### Scenario: Поврежденный или вредоносный data-scope-prefix отклоняется клиентским JS в режиме fail-closed
- **GIVEN** DOM-элемент `<main>` содержит невалидный атрибут `data-scope-prefix="//evil.example"` или `data-scope-prefix="javascript:alert(1)"`
- **WHEN** `resolveScopedNavHref` вычисляет адрес раздела для хоткеев `20_inbox_triage.js` или палитры `10_cmdk.js`
- **THEN** невалидный префикс отбрасывается и навигация безопасно откатывается к корневому разделу (например `/tasks`), никогда не формируя внешний или `javascript:` URL.

### Requirement: Единые канонические пути в REST API и исходящих уведомлениях с обратной совместимостью
Эндпоинты REST API (`action_pages.go`, `decision_routes.go`, `task_mail_messages.go`, `task_mail_helpers.go`, `task_mail_inbox.go`, `handoffs.go`, `ui_notifications.go`, `ui_search.go`, `routes_specs.go`, `routes_proposals.go`, `routes_adrs.go`) и контур исходящих уведомлений (`internal/api/action_pages.go`, `internal/notify/dispatcher.go`) MUST возвращать и доставлять единые канонические адреса из `internal/contracts`, совпадающие с Web UI:
- существующие поля OpenAPI (`page_path`, `thread_path`, `message_path`, `url_path`, `review_path`, `action_page_url`, `href`) MUST сохранять свои имена и типы, возвращая канонические иерархические пути (`/<project>/pages/<id>`, `/<project>/tasks/<ticket_or_uuid>`, `/<project>/tasks/<ticket_or_uuid>#msg-<id>`, `/<project>/tasks/<ticket_or_uuid>#handoff-<id>`, `/<project>/reviews/<ticket_or_uuid>`, `/<project>/<repo>/specs/<slug>`, `/<project>/proposals/<id>`, `/<project>/adrs/<id>` / `/<project>/<repo>/adrs/<id>`);
- ответы REST API спецификаций, предложений и ADR MUST включать обратно совместимое опциональное поле `web_url` (`omitempty`) с каноническим путем ресурса;
- при создании уведомления уровня L1-L3 `NotificationEvent.WebURL` MUST строиться через канонический резолвер и `contracts.JoinBaseURL(deps.PublicBaseURL, canonicalPath)`, а `internal/notify.Dispatcher` MUST в режиме fail-closed блокировать доставку при наличии секретов, PII, недопустимой схемы (`javascript:`, `data:`), userinfo, `//` или управляющих символов в `WebURL`, не записывая сырой URL в `audit_events`.

#### Scenario: REST API возвращает канонические иерархические пути с сохранением совместимости полей OpenAPI
- **GIVEN** в проекте `payments` с репозиторием `payments/ledger` созданы задача `SDD-25`, страница действия, сообщение в треде, handoff, спецификация `checkout-api`, предложение и сервисный ADR
- **WHEN** клиент вызывает `POST /api/v1/pages`, `POST /api/v1/tasks/{id}/messages`, `GET /api/v1/tasks/{id}/messages`, `POST /api/v1/tasks/{id}/handoffs`, `GET /api/v1/inbox`, `GET /api/v1/ui/notifications`, `GET /api/v1/specs/checkout-api` и `GET /api/v1/proposals/{id}`
- **THEN** ответы сохраняют все существующие поля JSON OpenAPI и возвращают канонические пути: `page_path = "/payments/pages/<page-id>"`, `thread_path = "/payments/tasks/SDD-25"`, `message_path = "/payments/tasks/SDD-25#msg-<msg-id>"`, handoff `thread_path = "/payments/tasks/SDD-25#handoff-<hid>"`, `review_path = "/payments/reviews/SDD-25"`, `url_path` и `href` в inbox/notifications с каноническими путями, а также `web_url` на спецификации (`/payments/ledger/specs/checkout-api`) и предложении (`/payments/proposals/<prop-id>`).

#### Scenario: Исходящие уведомления передают канонический WebURL и fail-closed блокируют опасные схемы и секреты
- **GIVEN** сервер `ctx-serve` с заданным `PublicBaseURL = "https://hub.internal"` и настроенным `notify.Dispatcher`, а также задача `SDD-25` в проекте `payments`
- **WHEN** создается страница действия уровня `L2` для задачи `SDD-25`, и отдельно в `Dispatcher.Dispatch` передается событие с `WebURL = "javascript:alert(1)"` или `WebURL = "//evil.example/p"`
- **THEN** уведомление для страницы действия получает `WebURL = "https://hub.internal/payments/pages/<page-id>"` (совпадающий с `data-copy-url` в Web UI), а опасные `WebURL` блокируются диспетчером в режиме fail-closed без отправки в каналы и без записи сырого URL в аудит.

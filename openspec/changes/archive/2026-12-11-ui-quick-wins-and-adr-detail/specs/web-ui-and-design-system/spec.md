# Capability: web-ui-and-design-system (delta)

## MODIFIED Requirements

### Requirement: Templ SSR для страниц действия (/pages/{id}) и согласования (/reviews/{id})
Страницы `/pages/{id}` (включая повторный рендер при ошибке валидации `POST /pages/{id}/respond`) и `/reviews/{id}` MUST рендериться типобезопасными `templ`-компонентами `views.ActionPage` (`internal/api/views/action_page.templ`) и `views.ReviewPage` (`internal/api/views/review_page.templ`), обернутыми в `views.BaseLayout`, с сохранением контрактов документов и форм ответа и подписи.

Страница `/pages/{id}` MUST сохранять двухколоночный макет, `data-annotatable="true"` для открытых комментируемых страниц, баннер устаревшей версии (`data-latest-action-page`), многораздельные вкладки документа (`[data-doc-tabs]`, `#tab-all`) или оглавление (`TOCMobile`/`TOCDesktop`), список источников (`#sources-section`), секцию решения (`#decision-section`) для всех состояний (`open` с CSRF/SHA-256/L3/структурированными замечаниями `x-data="sidebarNav"`, `answered` с `#decision-receipt` без `<form>`, `closed`, read-only), видимый липкий `[data-action-dock]` и липкий правый `<aside>` с `h-8` действиями и копированием канонической ссылки (`data-copy-url`).

Страница `/reviews/{id}` MUST сохранять двухколоночный макет, `article.ctx-main-col`, дифф требований (`#req-{idx}`, `data-ann-req`), открытые вопросы и источники спецификации, блок поручения/сдачи, секцию подписи `#sign-section` (`#key-reg-box`, `#sign-error`, `#sign-receipt`, `#ann-box` с `x-data="sidebarNav"`, `#confirm-btn`), сворачиваемый снимок `RawSnapshotText`, видимый липкий `[data-action-dock]`, липкий правый `<aside>` (`#browser-key-row`, `#browser-key-copy`) и клиентскую подпись WebCrypto Ed25519 без небезопасной подстановки строк в тело `<script>`.

#### Scenario: Открытая страница действия /pages/{id} рендерится через templ с формой ответа и замечаниями
- **GIVEN** авторизованный пользователь и открытая страница действия уровня `L3` с разрешенными комментариями и несколькими разделами документа
- **WHEN** пользователь запрашивает `GET /pages/{id}`
- **THEN** ответ возвращает `200 OK`, строгий CSP и `Cache-Control: no-store`, рендерит `views.ActionPage` внутри `views.BaseLayout` с `data-annotatable="true"`, вкладками `[data-doc-tabs]`, формой `POST /pages/{id}/respond` с `_csrf`, `page_sha256`, чекбоксом `confirm_l3`, блоком замечаний `data-ann-rows` и правым сайдбаром без inline-атрибутов `style=""`.

#### Scenario: Отвеченная или недоступная страница /pages/{id} не содержит форму ответа и соблюдает ACL
- **GIVEN** уже отвеченная страница действия и закрытая страница, адресованная другому пользователю
- **WHEN** авторизованный пользователь открывает отвеченную страницу `GET /pages/{id}`, а затем запрашивает чужую ограниченную страницу или отправляет `POST /pages/{id}/respond` с устаревшим `page_sha256`
- **THEN** отвеченная страница рендерит `#decision-receipt` и не содержит ни одного элемента `<form>`; чужая ограниченная страница возвращает `404 Not Found`; отправка с устаревшим `page_sha256` перерендеривает `views.ActionPage` со статусом ошибки и блоком `#err-stale_sha`.

#### Scenario: Страница согласования /reviews/{id} рендерится через templ с WebCrypto-подписью и диффом требований
- **GIVEN** авторизованный администратор с cookie-сессией и активное pending-согласование задачи с валидным 64-символьным `snapshot`
- **WHEN** администратор запрашивает `GET /reviews/{id}?snapshot=<sha256>`
- **THEN** ответ возвращает `200 OK`, рендерит `views.ReviewPage` внутри `views.BaseLayout` с `data-annotatable="true"`, карточками требований `data-ann-req`, секцией `#sign-section`, `#confirm-btn`, `#ann-box`, `#browser-key-row` и параметрами подписи, переданными через безопасные `data-*` атрибуты без inline `style=""`.

#### Scenario: Некорректный или устаревший snapshot на /reviews/{id} рендерит ошибку без формы подписи
- **GIVEN** авторизованный пользователь и задача с активным workflow
- **WHEN** пользователь запрашивает `GET /reviews/{id}?snapshot=invalid` или `GET /reviews/{id}?snapshot=<stale_sha256>`
- **THEN** при невалидном `snapshot` возвращается `400 Bad Request` с `role="alert"`, при устаревшем `snapshot` возвращается `200 OK` с сообщением об изменении версии, и в обоих случаях секция `#sign-section` и кнопка `#confirm-btn` отсутствуют в HTML.

#### Scenario: Dock available while reading

- **GIVEN** an authorized reader opens a long action page or review with a decision or signing section
- **WHEN** the reader scrolls through the document
- **THEN** the visible dock stays within reach, its jump link targets the corresponding section, and annotation count and queue navigation are available according to page state and permissions

## ADDED Requirements

### Requirement: Visible inline search in list toolbars

When an authorized user opens `/inbox`, `/tasks`, `/proposals`, `/specs`, or `/events`, the SSR toolbar MUST show a keyboard-focusable search input named `q` with an accessible name. The GET form and debounced HTMX requests MUST preserve active filters and apply the query to the existing results region.

#### Scenario: Accessible search in all five lists

- **GIVEN** an authorized user opens any of the five lists with an active filter and search query
- **WHEN** the server renders the list and the user edits the search field
- **THEN** the field is visible and focusable, displays the current query, and updates the results with the filter still applied

### Requirement: Editorial rendering for ADR detail

When an authenticated reader requests `/adrs/{id}`, the page MUST render the body using Editorial Markdown, with a single page title and a Passport containing the ADR metadata. On desktop the Passport and TOC MUST use a sticky sidebar. TOC links MUST point to rendered section headings and MUST be omitted when there are no headings. A missing ADR or a storage failure MUST return the shared HTML error view with HTTP 404 or 500 respectively and a generic message.

#### Scenario: ADR Markdown, anchors, and Passport

- **GIVEN** an ADR body starts with a heading matching its title and contains section headings, a list, and a fenced code block
- **WHEN** an authenticated reader requests the detail page
- **THEN** the title appears once, the body renders the list and code block, and the Passport and TOC render with links to the section anchors

#### Scenario: ADR without headings

- **GIVEN** an ADR body contains paragraphs and no headings
- **WHEN** an authenticated reader requests the detail page
- **THEN** the body and Passport render without TOC links

#### Scenario: ADR storage failure and missing record

- **GIVEN** the ADR lookup returns a missing record or an unexpected storage error
- **WHEN** an authenticated reader requests the detail page
- **THEN** the response uses the shared error view with status 404 or 500 respectively and omits the underlying storage error

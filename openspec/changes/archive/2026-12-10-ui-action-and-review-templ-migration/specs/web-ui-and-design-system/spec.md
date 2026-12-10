# Delta Specification: web-ui-and-design-system

## MODIFIED Requirements

### Requirement: Чистый Go SSR, строгий CSP и встроенные статические ассеты
Веб-интерфейс CTX Hub MUST рендериться на чистом Go исключительно через типобезопасные `a-h/templ` компоненты (`internal/api/views/`) без использования `html/template` для HTML-страниц, с локально встроенным HTMX (`allowEval=false`, `selfRequestsOnly=true`) и встроенными ассетами `styles.css` и `ui_enhance.js` через `internal/web.AssetRegistry`, без сред выполнения Node.js, Bun, TypeScript или Python. Каталог `internal/api/templates/` MUST NOT содержать legacy-файлов `*.html` и SHALL использоваться только для встроенных статических CSS/JS ассетов. Статические ассеты SHALL раздаваться по content-hashed маршрутам `/assets/<name>.<hash12>.<ext>` с заголовками `ETag`, `Cache-Control: public, max-age=31536000, immutable`, `X-Content-Type-Options: nosniff` и поддержкой `304 Not Modified`. Все HTML-страницы MUST возвращать `Cache-Control: no-store` и строгий заголовок `Content-Security-Policy` (`default-src 'none'; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'; connect-src 'self'; img-src 'none'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'`), не содержать inline-атрибутов `style=""`, внешних URL (`http://`/`https://`), `<img>` и `data:image/`, а неавторизованным запросам отдавать изолированную форму входа (`#login-form`) строго до чтения данных из БД.

#### Scenario: Встроенная файловая система templates не содержит legacy HTML-шаблонов
- **GIVEN** собранный пакет `internal/api` со встроенной `templateFS`
- **WHEN** выполняется проверка файлов в `internal/api/templates/`
- **THEN** в `internal/api/templates/` отсутствует хотя бы один файл с расширением `.html` (`action_page.html`, `review_page.html`, `inbox.html`, `thread.html` удалены), а статические ассеты (`styles.css`, `ui/*.js`, vendored JS) остаются доступными через `AssetRegistry`.

## ADDED Requirements

### Requirement: Templ SSR для страниц действия (/pages/{id}) и согласования (/reviews/{id})
Страницы `/pages/{id}` (включая повторный рендер при ошибке валидации `POST /pages/{id}/respond`) и `/reviews/{id}` MUST рендериться типобезопасными `templ`-компонентами `views.ActionPage` (`internal/api/views/action_page.templ`) и `views.ReviewPage` (`internal/api/views/review_page.templ`), обернутыми в `views.BaseLayout`, с 100% функциональным паритетом относительно удаленных `action_page.html` и `review_page.html`.

Страница `/pages/{id}` MUST сохранять двухколоночный макет, `data-annotatable="true"` для открытых комментируемых страниц, баннер устаревшей версии (`data-latest-action-page`), многораздельные вкладки документа (`[data-doc-tabs]`, `#tab-all`) или оглавление (`TOCMobile`/`TOCDesktop`), список источников (`#sources-section`), секцию решения (`#decision-section`) для всех состояний (`open` с CSRF/SHA-256/L3/структурированными замечаниями `x-data="sidebarNav"`, `answered` с `#decision-receipt` без `<form>`, `closed`, read-only), скрытый `[data-action-dock]` и липкий правый `<aside>` с `h-8` действиями и копированием канонической ссылки (`data-copy-url`).

Страница `/reviews/{id}` MUST сохранять двухколоночный макет, `article.ctx-main-col`, дифф требований (`#req-{idx}`, `data-ann-req`), открытые вопросы и источники спецификации, блок поручения/сдачи, секцию подписи `#sign-section` (`#key-reg-box`, `#sign-error`, `#sign-receipt`, `#ann-box` с `x-data="sidebarNav"`, `#confirm-btn`), сворачиваемый снимок `RawSnapshotText`, скрытый `[data-action-dock]`, липкий правый `<aside>` (`#browser-key-row`, `#browser-key-copy`) и клиентскую подпись WebCrypto Ed25519 без небезопасной подстановки строк в тело `<script>`.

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

## Scenario -> Test Mapping

| Scenario | Automated Test |
| --- | --- |
| Встроенная файловая система templates не содержит legacy HTML-шаблонов | `TestNoLegacyHTMLTemplatesInEmbedFS` (`internal/api/templ_migration_wave5_test.go`) |
| Открытая страница действия /pages/{id} рендерится через templ с формой ответа и замечаниями | `TestActionPageTemplOpenL3AndTabs` (`internal/api/templ_migration_wave5_test.go`) + existing `internal/api/decision_flow_test.go`, `internal/api/editorial_ui_test.go` |
| Отвеченная или недоступная страница /pages/{id} не содержит форму ответа и соблюдает ACL | `TestActionPageTemplAnsweredStaleAndACL` (`internal/api/templ_migration_wave5_test.go`) + existing `internal/api/action_pages_test.go` |
| Страница согласования /reviews/{id} рендерится через templ с WebCrypto-подписью и диффом требований | `TestReviewPageTemplPendingSignAndDiff` (`internal/api/templ_migration_wave5_test.go`) + existing `internal/api/ui_review_flow_test.go` |
| Некорректный или устаревший snapshot на /reviews/{id} рендерит ошибку без формы подписи | `TestReviewPageTemplInvalidAndStaleSnapshot` (`internal/api/templ_migration_wave5_test.go`) |

# Design: web-ux-global-cmdk

## Architecture

### 1. Серверный эндпоинт `GET /api/v1/ui/search` (Huma v2)

Эндпоинт регистрируется в `internal/api/ui_search.go` через `registerUISearchRoutes(humaAPI, deps)` и вызывается из `NewRouter` в `internal/api/server.go`.

- **Аутентификация и безопасность:**
  - Маршрут находится под префиксом `/api/`, поэтому проходит через общий Huma middleware в `server.go`, который выполняет `authenticateWithHeaders` (поддерживает браузерную cookie `sdd_session`, `Authorization: Bearer` и `X-Workspace-Token`) строго до вызова обработчика.
  - Обработчик дополнительно проверяет `actor := actorFromCtx(ctx)`; при отсутствии актора возвращает `401 Unauthorized` без обращений к БД.
  - Ответ всегда содержит заголовок `Cache-Control: no-store`.
  - Доступен для всех активных ролей (`viewer`, `member`, `admin`), так как является read-only `GET`-эндпоинтом.
- **Параметры запроса (`UISearchInput`):**
  - `q` (`query:"q"`): строка поиска, очищается через `strings.TrimSpace`.
  - `limit` (`query:"limit"`): максимальное число элементов на категорию (по умолчанию `5`, ограничивается диапазоном `1..10`).
- **Контракт ответа (`UISearchOutput`):**
  - Заголовок `CacheControl string` (`header:"Cache-Control"`, значение `"no-store"`).
  - Тело `UISearchBody`:
    - `query` (`string`): нормализованный поисковый запрос.
    - `next_inbox_item` (`*UISearchItem`, `omitempty`): самый приоритетный открытый элемент из `buildUnifiedInbox(ctx, deps.Repo, actor, "mine", "", "", "", 1)`. Позволяет команде "Следующий открытый запрос во входящих" работать с любой страницы с учетом приоритета `L3 -> L2 -> L1` и audience ACL.
    - `groups` (`[]UISearchGroup`): непустые группы результатов в фиксированном порядке `pages`, `tasks`, `specs`, `proposals`. При пустом `q` массив `groups` пуст (`[]`), возвращается только `next_inbox_item`.
  - Структура `UISearchGroup`: `key` (`pages|tasks|specs|proposals`), `label` (русское название категории), `items` (`[]UISearchItem`).
  - Структура `UISearchItem`: `id`, `title`, `meta` (компактная мета-подпись: статус/ключ/тип без сырого тела Markdown), `href` (относительный путь `/p/{id}`, `/t/{id}`, `/s/{slug}`, `/r/{id}?snapshot=...`, `/proposals?q=...`).
- **Выборка и соблюдение ACL:**
  - **Страницы действий (`pages`, "Страницы действий"):** запрашиваются через `deps.Repo.ListActionPages(ctx, store.ActionPageFilter{ViewerActorID: actor.ID, ViewerIsAdmin: isAdmin, EnforceACL: true, Limit: 200})`. Фильтрация ACL (`team` vs `restricted`) выполняется в слое хранилища до `LIMIT`. Совпадение проверяется регистронезависимым буквальным поиском (`matchesLiteralQuery`) по `Title`, `ID`, `RequirementRef`, `VersionRef`, `TaskID`, `Kind`. В выдачу отдаются сначала открытые (`open`), затем остальные статусы, отсортированные по `UpdatedAt DESC`, не более `limit`. `href`: `/p/<id>`.
  - **Задачи (`tasks`, "Задачи"):** запрашиваются через `deps.Repo.ListTasks(ctx, store.TaskFilter{Limit: 200})`, сортируются по `UpdatedAt DESC`, сопоставляются по `TicketKey`, `Title`, `Description`, `ID`, `ChangeSlug`. `meta` содержит `TicketKey` и локализованный статус (`taskStatusLabel`). `href`: `/t/<id>`.
  - **Спецификации (`specs`, "Спецификации"):** запрашиваются через `deps.Repo.ListSpecs(ctx)` и активные материалы `deps.Repo.ListActiveMaterials(ctx, []contracts.ContextZone{contracts.ZoneConfirmed, contracts.ZoneTeam})`. Повторяется защитная логика из `specs_page.go`: если у спецификации задан `SourceMaterialID`, которого нет среди активных `confirmed`/`team` материалов (например, материал отозван `revoked`), его `BodyText` и `AbstractL0` очищаются и не участвуют в поиске. Сопоставление по `Slug`, `Title`, `Excerpt`, `BodyText`. `meta` содержит `slug` и `specStatusLabel`. `href`: `/s/<escaped_slug>`.
  - **Предложения (`proposals`, "Предложения"):** запрашиваются через `deps.Repo.ListProposals(ctx, "")`, сортируются по `CreatedAt DESC`, сопоставляются по `Title`, `BodyText`, `Kind`, `proposalKindLabel(Kind)`, `BlobSHA256`, `ID`. Если для предложения есть открытая ACL-видимая страница `ActionPageKindProposalApprove` (из уже загруженного ACL-списка страниц), `href` ведет на `/p/<page_id>`, иначе на `/proposals?q=<url.QueryEscape(title_or_id)>`. `meta` содержит `proposalKindLabel` и `proposalStatusLabel`.

### 2. Палитра команд `<dialog id="tg-cmdk">` и клавиатурная навигация (`ui_enhance.js`, `page_templates.go`, `styles.css`)

- **Маршрут `/team` (`g m`):**
  - В `ui_enhance.js` в карту быстрой навигации `g + <key>` добавляется `m: "/team"`.
  - В локальный список разделов `collectCmdkItems()` добавляется пункт `{ title: "Команда", meta: "g m · /team", href: "/team", group: "nav" }`.
  - В `hubUIFooterHTML()` (`internal/api/page_templates.go`) обновляются `placeholder` поля `#tg-cmdk-input` и подпись сочетаний клавиш в `.tg-cmdk-foot` (`g i/t/p/s/e/m разделы`).
- **Быстрые команды (категория `"Быстрые команды"`):**
  - `"Следующий открытый запрос во входящих"` (`action: "next-inbox"`): при открытии палитры (`openCmdk`) выполняется фоновый запрос `GET /api/v1/ui/search` (с пустым `q`, через `AbortController`) для получения `next_inbox_item`. Если `next_inbox_item` найден, подпись команды показывает его `title`/`meta` и клик/Enter переводит на `next_inbox_item.href`; если входящих нет или запрос еще не завершен, выполняется fallback на первую открытую ссылку в DOM `/inbox` либо переход на `/inbox`.
  - Переключение темы: `"Тема: Авто (системная)"`, `"Тема: Светлая"`, `"Тема: Темная"` (`action: "theme:system" | "theme:light" | "theme:dark"`), вызывающие существующую `applyTheme(mode)` и закрывающие диалог.
- **Дебаунс-поиск и `AbortController`:**
  - При вводе текста в `#tg-cmdk-input`:
    - Мгновенно фильтруются локальные пункты (`"Разделы"`, `"Быстрые команды"`, `"На этой странице"` -- заголовки `.tg-toc a` и ссылки текущей страницы).
    - При непустом `q` отменяются предыдущий таймер (`cmdkDebounceTimer`) и предыдущий контроллер (`cmdkAbortCtrl.abort()`), запускается дебаунс `180 ms`, после чего выполняется `fetch("/api/v1/ui/search?q=" + encodeURIComponent(q), { credentials: "same-origin", headers: { "Accept": "application/json" }, signal })`.
    - При закрытии диалога (`close` event / `Esc` / клик по backdrop) активный таймер и `AbortController` немедленно отменяются.
    - Ответ применяется только если текущий текст в `#tg-cmdk-input` все еще совпадает с запрошенным `q`.
    - При сетевой ошибке или `401`/`403` (кроме `AbortError`) отображается ненавязчивая строка статуса `.tg-cmdk-status`, а локальные разделы и команды остаются полностью работоспособными.
- **Безопасный DOM-рендеринг и группировка:**
  - `#tg-cmdk-list` очищается через `cmdkList.textContent = ""` и заполняется исключительно через `document.createElement` и `textContent` (без `innerHTML`).
  - Каждая непустая категория предваряется элементом `<li class="tg-cmdk-group" role="presentation">`.
  - Элементы со ссылками проверяются на безопасный относительный URL (`href.startsWith("/") || href.startsWith("#")`) и рендерятся как `<a class="tg-cmdk-item">`; команды рендерятся как `<button type="button" class="tg-cmdk-item">`.
  - Навигация стрелками `ArrowDown`/`ArrowUp` и активация `Enter` выбирают только `a.tg-cmdk-item, button.tg-cmdk-item`, игнорируя заголовки `.tg-cmdk-group` и строки состояния `.tg-cmdk-status`.
  - Серверные результаты дедуплицируются с локальными ссылками текущей страницы (если один и тот же `href` пришел с сервера, он показывается в своей серверной категории).
- **Стили (`internal/api/templates/styles.css`):**
  - Добавляются классы `.tg-cmdk-group`, `button.tg-cmdk-item` и `.tg-cmdk-status`, согласованные с переменными светлой и темной темы.

## Code Map

- `internal/api/ui_search.go` (новый) -- Huma v2 DTO (`UISearchInput`, `UISearchOutput`, `UISearchBody`, `UISearchGroup`, `UISearchItem`), `registerUISearchRoutes` (`GET /api/v1/ui/search`), ACL-фильтрация и группировка результатов по `pages`, `tasks`, `specs`, `proposals` и `next_inbox_item`.
- `internal/api/server.go` -- подключение `registerUISearchRoutes(humaAPI, deps)` в `NewRouter`.
- `internal/api/page_templates.go` -- обновление `hubUIFooterHTML` (`placeholder` у `#tg-cmdk-input` и подсказка `g i/t/p/s/e/m` в `.tg-cmdk-foot`).
- `internal/api/templates/ui_enhance.js` -- добавление `/team` (`g m`), быстрых команд (тема Light/Dark/System, следующий открытый запрос во входящих), дебаунс-запросов к `/api/v1/ui/search` с `AbortController`, группировки категорий и безопасного DOM-рендеринга без `innerHTML`.
- `internal/api/templates/styles.css` -- стили для `.tg-cmdk-group`, `button.tg-cmdk-item` и `.tg-cmdk-status`.
- `internal/api/ui_search_test.go` (новый) -- модульные и HTTP-тесты для `GET /api/v1/ui/search` (аутентификация до БД, cookie `sdd_session`, ACL `team` vs `restricted`, скрытие `revoked` материалов в `specs`, `next_inbox_item`, `Cache-Control: no-store`, OpenAPI 3.1 регистрация) и проверки отрендеренного HTML/JS/CSS (`ui_enhance.js`, `styles.css`, `hubUIFooterHTML`).

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

- 2026-12-08 (pass 1, Blind Hunter + Edge Case Hunter): intent_gap=0, bad_spec=0, patch=7 (high=0, medium=5, low=2), defer=0, reject=0. Addressed: (1) hardened `isSafeCmdkHref` against backslash/control-char open redirect via WHATWG `new URL` origin check + trimmed href; (2) passed `Query: query` to `ListActionPages`/`ListTasks` and fetched `openProposalPages` separately so searches beyond 200 items are not silently dropped; (3) cleared stale `cmdkRemoteGroups` on input change during debounce; (4) tracked `cmdkNextInboxLoaded` and removed unsafe DOM fallback to `/p/` links on empty inbox + re-fetched empty query when canceled; (5) called `cancelCmdkPending()` on `reinitEnhancedUI()` and link click; (6) capped `q` to 120 runes in backend and `maxlength="120"` on input; (7) added edge-case tests for `limit` clamping, empty inbox, whitespace/long/special-char `q`, and `viewer` role.

## Verification Strategy

- Модульные и HTTP-тесты `go test -race ./internal/api/... -run 'TestUISearch|TestCmdk'`, покрывающие каждый `Scenario:` из `specs/action-pages/spec.md`:
  - `401 Unauthorized` без сессии/токена до чтения БД;
  - `200 OK` по cookie `sdd_session` с заголовком `Cache-Control: no-store` и сгруппированными результатами (`pages`, `tasks`, `specs`, `proposals`);
  - строгая изоляция `restricted`-страниц (как в `groups`, так и в `next_inbox_item`) и отозванных (`revoked`) материалов в спецификациях;
  - приоритетный порядок `next_inbox_item` (`L3 -> L2 -> L1`);
  - наличие в `hubUIFooterHTML`, `ui_enhance.js` и `styles.css` маршрута `/team` (`g m`), быстрых команд (переключение темы и следующий открытый запрос), `AbortController`, дебаунса, группировки категорий и отсутствие `innerHTML` в логике палитры.
- Полный прогон `go vet ./...`, `go test -race ./...` и `ctx agent spec validate` перед финализацией.

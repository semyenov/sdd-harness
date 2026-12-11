# Proposal: SDD-101 Единые канонические URL CTX Hub -- Волна 3 (сквозная унификация ссылок Web UI, JS, REST API, CLI, TUI, MCP и уведомлений)

## Мотивация (Why)

Волны 1 и 2 задачи `SDD-101` (предложение `d09807e9-eead-4f21-804e-867b839cbf7e`), уже слитые в `main`, заложили фундамент унифицированной иерархии адресов:
- **Волна 1 (`sdd-101-unified-urls-wave1`)** добавила реестры зарезервированных сегментов уровней L1/L2, листовой pure-Go построитель канонических URL в `internal/contracts/weburl.go`, аудит коллизий и хранение `repositories.project_id`/`repo_slug`, `spec_revisions`, `specs.project_id`/`repo_id` и `tasks.project_key` в PostgreSQL 17 и `MemoryStore`.
- **Волна 2 (`sdd-101-unified-urls-wave2` + `sdd-101-wave2-merge-reconcile`)** активировала иерархические SSR-маршруты `/projects`, `/<project>/...`, `/<project>/<repo>/...`, просмотр неизменяемых ревизий `/revisions/{rev}`, изоляцию прямых ссылок от cookie `ctx_repo` (`SDD-97`), редиректы `302 Found` со старых плоских адресов и ACL-фильтрованную страницу выбора `views.DisambiguationPage` без existence oracle.

Несмотря на готовность маршрутизации, сквозная генерация ссылок во всех точках входа остается разрозненной и по-прежнему опирается на устаревшие плоские пути (`/tasks/{id}`, `/pages/{id}`, `/specs/{slug}`, `/proposals/{id}`, `/adrs/{id}`, `/reviews/{id}`):

1. **Навигация Web UI и карточки SSR.** В сайдбаре (`internal/api/views/nav.templ`) ссылки разделов жестко указывают в корень (`/tasks`, `/specs`, `/adrs`, `/proposals`, `/agents`, `/timeline`, `/architecture`), а переключение проекта или репозитория (`POST /ui/repo`) оставляет пользователя на плоском адресе вместо перехода на канонический `/<project>/...` или `/<project>/<repo>/...`. Карточки списков, поиск Cmd+K (`ui_search.go`), лента событий (`events_page.go`), тред задачи (`thread_page_view.go`), страницы действий (`action_pages_ssr.go`), ADR (`ui_adrs.go`), предложения (`proposals_page.go`), согласования (`review_page.go`) и входящие (`inbox_page.go`, `task_mail_inbox.go`) все еще формируют плоские пути, вызывая лишние `302`-редиректы или неоднозначность. На карточках `thread.templ` и `action_page.templ` кнопка `data-copy-url` копирует плоский путь, а на `adrs.templ` и `review_page.templ` кнопка копирования канонической ссылки отсутствует.
2. **Хрупкий клиентский JavaScript.** Модуль `internal/api/templates/ui/30_sse_refresh.js` проверяет `window.location.pathname === "/tasks"` и `window.location.pathname.startsWith("/tasks/")`, из-за чего мягкое SSE-обновление перестает работать на иерархических адресах `/<project>/tasks`, `/<project>/<repo>/tasks` и `/<project>/tasks/SDD-25`, а `describeSSEEvent` формирует плоские ссылки без учета канонического пути из payload события. Хоткеи `g t`, `g s`, `g p`, `g d`, `g a`, `g r`, `g e`, `g l` в `20_inbox_triage.js` и список разделов в `10_cmdk.js` игнорируют активный проектный или репозиторный scope.
3. **Разнобой ссылок между REST API, CLI, TUI, MCP и уведомлениями.** REST API (`action_pages.go`, `decision_routes.go`, `task_mail_*.go`, `handoffs.go`, `ui_notifications.go`), команды CLI (`cmd/ctx` для `page`, `mail`, `handoff`, `propose`, `spec get`, `open`), TUI (`internal/tui/inlinehelper`), MCP-инструменты (`internal/mcp/server.go`, в которых вообще нет поля `web_url`) и исходящие уведомления (`internal/notify`) отдают разные форматы ссылок, не совпадающие с кнопкой "Скопировать ссылку" в браузере.

Данное изменение реализует финальную **Волну 3 из 3** задачи `SDD-101` -- сквозное переключение всех поверхностей CTX Hub и клиента CTX на единый авторитетный построитель канонических URL из `internal/contracts`.

## Карта поставки по трем волнам

| Волна | Имя изменения | Состав | Статус |
|-------|---------------|--------|--------|
| Волна 1 | `sdd-101-unified-urls-wave1` | Реестры L1/L2, построитель URL в `internal/contracts`, аудит коллизий, схема PostgreSQL 17 и `MemoryStore` для `repo_slug`, `spec_revisions`, `project_key`. | Слита в `main` |
| Волна 2 | `sdd-101-unified-urls-wave2` | Иерархические chi/SSR-маршруты, изоляция `ctx_repo` (`SDD-97`), просмотр неизменяемых ревизий, `302`-редиректы и ACL-дизамбигуация. | Слита в `main` |
| Волна 3 | `sdd-101-unified-urls-wave3` | Сквозная унификация ссылок в Web UI, сайдбаре, `POST /ui/repo`, фронтенд-JS (SSE, хоткеи, Cmd+K), REST API, CLI, TUI, MCP и уведомлениях. | Текущее изменение |

## Что изменяется (What Changes)

1. **Единые канонические ссылки в Web UI и SSR (`internal/api/`, `internal/api/views/`):**
   - Сайдбар (`nav.templ`, `page_templates.go`, `views/types.go`): при выбранном проекте ссылки проектных разделов ведут напрямую на `/<project>/<section>`, при выбранном репозитории ссылки репозиторных разделов ведут на `/<project>/<repo>/<section>` (проектный раздел `timeline` -- на `/<project>/timeline`), а глобальные разделы (`/inbox`, `/projects`, `/team`) всегда остаются в корне. Хлебные крошки используют тот же канонический маршрут раздела.
   - Переключатель проекта/репозитория (`POST /ui/repo` в `internal/api/repo_scope.go`): перенаправляет (`303 See Other`, `Cache-Control: no-store`) на канонический URL выбранного scope и текущего раздела, сохраняя CSRF-проверку и fail-closed защиту от open-redirect.
   - Все списки, карточки, лента событий (`events_page.go`), поиск Cmd+K (`ui_search.go`), уведомления в шапке (`ui_notifications.go`), тред задачи (`thread_page_view.go`, `routes_task_continuity.go`, `task_subscriptions.go`), страницы действий (`action_pages_ssr.go`, `action_pages_respond.go`), предложения (`proposals_page.go`, `views/proposals.templ`), ADR (`ui_adrs.go`, `views/adrs.templ`), ревью (`review_page.go`, `views/review_page.templ`), агенты (`agents_page.go`, `agent_leases.go`), таймлайн (`timeline_page.go`), входящие (`inbox_page.go`, `task_mail_inbox.go`) и архитектура (`architecture_page.go`, `architecture_svg.go`) формируют ссылки строго через канонические билдеры `internal/contracts` (включая единый проектный URL задачи `/<project>/tasks/<ticket_or_uuid>` из любых репозиторных и проектных списков).
   - Кнопка "Скопировать ссылку" (`data-copy-url`) унифицируется и размещается на всех 6 типах детальных карточек: `spec_detail`, `proposal_detail`, `thread`, `action_page`, `adr_detail` и `review`.

2. **Устойчивый клиентский JavaScript (`internal/api/templates/ui/`):**
   - `views.mainStreamAttrs` добавляет на `<main>` явные атрибуты `data-page-kind`, `data-scope-prefix` и `data-project-prefix`.
   - `30_sse_refresh.js`: `getSoftRefreshTarget()` опирается на `data-page-kind` (а не на жесткое сравнение `window.location.pathname`), обеспечивая мягкое HTMX-обновление на `/<project>/...`, `/<project>/<repo>/...` и плоских маршрутах; `describeSSEEvent()` берет канонический относительный путь из payload события (`web_url` / `url_path` / `page_path` / `thread_path`) с валидацией same-origin и безопасным fallback.
   - `20_inbox_triage.js` и `10_cmdk.js`: горячие клавиши (`g t`, `g s`, `g p`, `g d`, `g a`, `g r`, `g e`, `g l`) и навигация в Cmd+K учитывают `data-scope-prefix` / `data-project-prefix` с `<main>`, сохраняя глобальные маршруты (`g i` -> `/inbox`, `g m` -> `/team`, `/projects`).

3. **Единые браузерные адреса в REST API, CLI, TUI, MCP и уведомлениях:**
   - REST API (`action_pages.go`, `decision_routes.go`, `task_mail_*.go`, `handoffs.go`, `ui_notifications.go`, `ui_search.go`, `routes_specs.go`, `routes_proposals.go`): возвращает канонические иерархические пути в существующих полях (`page_path`, `thread_path`, `message_path`, `url_path`, `review_path`, `action_page_url`, `href`) и добавочных совместимых полях `web_url` (`omitempty`) для спецификаций, предложений и ADR.
   - `internal/contracts/weburl.go`: добавляет stdlib-only fail-closed хелпер `JoinBaseURL(baseURL, canonicalPath)` для безопасной склейки базового URL хаба с каноническим путем без userinfo и open-redirect.
   - `cmd/ctx/`, `internal/ctxclient/`, `internal/tui/inlinehelper/`: единый браузерный адрес для `ctx agent page`, `ctx agent mail`, `ctx agent handoff`, `ctx agent propose`, `ctx agent spec get` (новое поле `spec_url`), `ctx open` (с учетом локального проекта/репозитория) и карточек TUI, полностью совпадающий с `data-copy-url` в Web UI.
   - `internal/mcp/server.go` + `cmd/ctx-serve/main.go`: конфигурируемый базовый публичный URL хаба (`CTX_PUBLIC_URL`) и поле `web_url` в ответах `sdd_get_spec`, `sdd_get_adr`, `sdd_list_adrs`, а также в элементах `sdd_get_context_pack` и `sdd_search_context` при наличии сопоставленного объекта.
   - `internal/notify/` + `internal/api/action_pages.go`: передача канонического `WebURL` в `NotificationEvent` и fail-closed валидация схемы и отсутствия секретов/PII перед доставкой.

4. **Негативные сценарии и инварианты безопасности:**
   - Fail-closed проверка всех URL против open-redirect (`//evil`, `https://evil`), обхода пути (`..`), обратных слэшей, управляющих символов, userinfo и опасных схем (`javascript:`, `data:`).
   - Безопасный разрешенный глобальный fallback для legacy-записей без `project_id`/`repo_slug` без паники и без формирования путей вида `//...`.

## Границы и ограничения (Boundaries & Constraints)

- **Стек pure Go 1.26+, единый `go.mod`:** без добавления Node.js, Bun, TypeScript или Python для собственных сервисов, UI или хуков.
- **Два бинарника:** сохраняется архитектура `cmd/ctx` (включая fast-path `ctx hook` `<25 ms` и совместимость `argv[0]`) и `cmd/ctx-serve` (включая `/install.sh` и `/downloads`).
- **Границы C3 (`openspec/architecture.yaml`):** ZERO правок в `openspec/architecture.yaml`; `ctx agent arch check --dir .` обязан проходить с `0` нарушений. `internal/contracts` остается stdlib-only leaf-пакетом.
- **База данных:** PostgreSQL 17 и `MemoryStore` не требуют новых SQL-миграций (все нужные колонки и индексы уже добавлены в Волне 1).
- **Граница OpenViking AGPL-3.0:** без изменений; немодифицированный контейнер, доступ только по HTTP/MCP, запись в `viking://resources/` только через governance-слой `ctx-serve`.
- **Безопасность, CSP, приватность и герметичность:** строгий CSP, `Cache-Control: no-store`, ноль inline `style=""`, fail-closed сканирование секретов/PII, отсутствие сырых PII/учетных данных/промптов в логах и `audit_events`, герметичные тесты (`CTX_HOME`/`HOME`/`t.TempDir()`).

## Явные не-цели (Non-Goals)

- Полное удаление плоских маршрутов совместимости (`/tasks`, `/specs`, `/proposals`, `/adrs`, `/architecture`, `/agents`, `/events`, `/timeline`, `/tasks/{id}`, `/specs/{slug}`, `/pages/{id}`, `/proposals/{id}`, `/adrs/{id}`, `/reviews/{id}`): плоские списки и `302`-редиректы детальных страниц сохраняются ради обратной совместимости закладок и внешних клиентов.
- Новые миграции PostgreSQL 17 или изменение схемы OpenViking.
- Переименование или удаление существующих JSON-полей OpenAPI (`page_path`, `thread_path`, `message_path`, `url_path`, `review_path`, `href`): меняются только их значения на канонические пути, а новые поля (`web_url`, `spec_url`) добавляются обратно совместимо.
- Изменение логики подписи Ed25519 на странице `/reviews/{id}` или алгоритмов поиска OpenViking.

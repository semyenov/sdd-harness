# Design: Внедрение templ для SSR-каркаса и типобезопасных компонентов (adopt-templ-ssr-layout)

## Architecture

### Пакетная структура и C3-границы

Новый пакет `internal/api/views` регистрируется в `openspec/architecture.yaml` внутри компонента `api`:

```yaml
  - id: api
    description: Huma v2 REST API, auth middleware, SSE hub and SSR pages
    packages:
      - internal/api
      - internal/api/views
```

Направление зависимостей строго одностороннее:
- `internal/api` -> `internal/api/views` (адаптация внутренних view-моделей и рендер в `bytes.Buffer` внутри `renderHTML` / `renderTempl`);
- `internal/api/views` -> `github.com/a-h/templ`, `internal/web` (только тип `web.TOCHeading`), stdlib (`strconv`, `strings`).
- `internal/api/views` НЕ импортирует `internal/api`, `internal/store`, `internal/contracts` или `internal/security`. Это делает слой представлений чистым, тестируемым изолированно и свободным от циклов импорта.

### Типы данных и компоненты в `internal/api/views`

1. `internal/api/views/types.go` (и `//go:generate go run github.com/a-h/templ/cmd/templ@latest generate`):
   - `AssetPaths`:
     - `StylesPath string` (из `uiAssets.styles.path`)
     - `HTMXPath string` (из `uiAssets.htmx.path`)
     - `UIEnhancePath string` (из `uiAssets.uiEnhance.path`)
   - `NavShell`:
     - `ActorID`, `ActorName`, `CSRFToken`
     - `InboxCount`, `ProposalsCount`, `AgentsCount`
     - `AgentsState`
     - `StreamEpoch`, `StreamCursor`
   - `LayoutConfig`:
     - `Title string` (полный текст `<title>`, например `"Вход — CTX"` или `"Агенты — CTX"`)
     - `ActiveNav string` (активный раздел, например `"agents"`, пусто для login)
     - `Shell *NavShell` (`nil` для неавторизованных страниц вроде `LoginPage`; не-`nil` для авторизованных страниц с `TopNav`, `<main class="tg-shell" data-stream-epoch=... data-stream-cursor=...>`, `UIFooter`)
     - `Assets AssetPaths`
     - `DisableHistory bool` (опциональный `hx-history="false"` для будущей миграции `team.html`)
   - `AgentCard` и `AgentsPageData` -- экспортируемые DTO для `AgentsPage`, зеркально отражающие поля текущих `agentCardView` и `agentsPageView`.

2. `internal/api/views/layout.templ` -> `internal/api/views/layout_templ.go`:
   - `templ BaseLayout(cfg LayoutConfig)`:
     - Рендерит `<!doctype html><html lang="ru"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>{ cfg.Title }</title>...</head><body>...</body></html>`.
     - В `<head>` вставляет theme boot script (`localStorage.getItem("sdd_theme")` с установкой `data-theme` на `document.documentElement`) и `<link rel="stylesheet" href={ cfg.Assets.StylesPath }>`.
     - Если `cfg.Shell == nil`: рендерит `{ children... }` напрямую в `<body>` (без `TopNav`, без `data-stream-epoch`, без `UIFooter`, без `data-logout` -- сохраняя строгую изоляцию неавторизованной страницы входа).
     - Если `cfg.Shell != nil`: рендерит `@TopNav(cfg.ActiveNav, *cfg.Shell)`, затем `<main class="tg-shell" data-stream-epoch={ cfg.Shell.StreamEpoch } data-stream-cursor={ strconv.FormatInt(cfg.Shell.StreamCursor, 10) }>` (с `hx-history="false"` при `cfg.DisableHistory`), внутри `{ children... }`, затем `@UIFooter(cfg.Assets)`.
   - `templ TopNav(active string, shell NavShell)`:
     - Полностью воспроизводит DOM `hubTopNavHTML`: `<header class="tg-topbar-wrap">`, `<nav class="tg-topnav" aria-label="Разделы">`, логотип `<a href="/inbox" class="tg-brand"><span class="tg-brand-mark" aria-hidden="true"></span>CTX</a>`, основные ссылки с `hx-boost="true"` (`#tg-nav-inbox`, `/tasks`, `/specs`, `#tg-nav-agents`), кнопку `#tg-nav-more-btn` (`popovertarget="tg-more-popover"`, класс `active` при `proposals`/`architecture`/`events`/`team`, `data-count` при `ProposalsCount > 0`), `#tg-more-popover` (`popover`, `hx-boost="true"`, ссылки `#tg-nav-proposals`, `/architecture`, `/events`, `/team`), правую панель (`data-open-cmdk` `Ctrl+K`, `.tg-prefs-btn` с `popovertarget="tg-prefs-popover"`, `aria-label` и `title`), `#tg-htmx-bar`, и `#tg-prefs-popover` (информация о пользователе при `ActorID != ""`, переключатель темы `system`/`light`/`dark`, подсказка клавиш, кнопка `Выйти` с `data-logout` и `data-csrf-token` при непустом `CSRFToken`).
   - `templ UIFooter(assets AssetPaths)`:
     - Полностью воспроизводит DOM `hubUIFooterHTML`: `<dialog id="tg-cmdk" class="tg-cmdk" aria-label="Быстрый переход">` с полем `#tg-cmdk-input`, списком `#tg-cmdk-list` и подсказками горячих клавиш (`j`/`k`, `/`, `g i/t/a/p/s/e/m`, `Ctrl+Enter`), `#tg-sse-toast` (`role="status"`, `aria-live="polite"`, `#tg-sse-text`, `#tg-sse-open`, `#tg-sse-reload`, `#tg-sse-dismiss`), `<script src={ assets.HTMXPath }></script>`, inline-конфигурацию `htmx.config` (`allowEval=false`, `selfRequestsOnly=true`, `includeIndicatorStyles=false`), и `<script src={ assets.UIEnhancePath }></script>`.
   - `templ TOCMobile(items []web.TOCHeading)`:
     - При `len(items) == 0` не рендерит ничего.
     - Иначе рендерит `<details class="tg-toc-mobile"><summary class="tg-toc-mobile-summary">Оглавление ({ strconv.Itoa(len(items)) })</summary><ul class="tg-toc-mobile-list">...</ul></details>` с `class={ "tg-toc-l" + strconv.Itoa(it.Level) }` и безопасным `href={ templ.SafeURL("#" + it.ID) }` (при валидном якорном фрагменте без `javascript:`).
   - `templ TOCDesktop(items []web.TOCHeading)`:
     - При `len(items) == 0` не рендерит ничего.
     - Иначе рендерит `<nav class="tg-aside-card tg-toc-desktop" aria-label="Оглавление"><h2 class="tg-aside-title">Оглавление</h2><ul class="tg-toc">...</ul></nav>`.

3. `internal/api/views/login.templ` -> `internal/api/views/login_templ.go`:
   - `templ LoginPage(assets AssetPaths)`:
     - Оборачивает контент в `@BaseLayout(LayoutConfig{Title: "Вход — CTX", Assets: assets})`.
     - Внутри: `<main class="tg-login-shell">`, `.tg-login-card`, кикер `CTX`, `h1` `"Вход в CTX"`, `#login-form` с `<label class="tg-field-label" for="token-input">`, `<input id="token-input" ...>`, `#login-btn`, подсказка `ctx setup`, `#login-error`, и inline `<script>` для `POST /api/v1/auth/session`.
     - Не содержит `localStorage.setItem`, `sessionStorage`, `data-stream-epoch`, `data-count=`, `data-agents-state=`, `data-logout`, `style="`.

4. `internal/api/views/agents.templ` -> `internal/api/views/agents_templ.go`:
   - `templ AgentsPage(data AgentsPageData, assets AssetPaths)`:
     - Оборачивает контент в `@BaseLayout(LayoutConfig{Title: "Агенты — CTX", ActiveNav: "agents", Shell: &data.Shell, Assets: assets})`.
     - Внутри: `<header class="tg-page-head">`, `#agents-region`, вкладки `#agents-filter-tabs` с HTMX-атрибутами (`hx-get`, `hx-target="#agents-list-wrap"`, `hx-select="#agents-list-wrap"`, `hx-select-oob="#agents-filter-tabs"`, `hx-swap="outerHTML"`, `hx-push-url="true"`), `#agents-list-wrap` с пустым состоянием или списком `.tg-agents-cards` (статус, heartbeat/stale, ссылка на задачу, `<progress class="tg-agent-progress-bar">`, worktree + кнопка копирования `data-copy-text`, активность, заметка, баннер конфликта, кнопки действий и POST-форма `/leases/release` с `csrf_token`, `worktree_key`, `return_to`).

### Интеграция с `internal/api` и совместимость с `html/template`

- В `internal/api/ui_assets.go` добавляется метод `(r uiAssetRegistry) viewPaths() views.AssetPaths`, возвращающий версионированные пути `styles`, `htmx`, `uiEnhance`.
- В `internal/api/page_templates.go`:
  - Добавляется вспомогательная функция `renderComponentToString(c templ.Component) string` (использует `context.Background()` и `strings.Builder`; при ошибке рендера паникует/логирует только техническую ошибку без секретов, но для in-memory `strings.Builder` ошибка записи невозможна) и конвертер `toViewNavShell(shell navShellView) views.NavShell`.
  - `hubTopNavHTML`, `hubUIFooterHTML`, `renderTOCMobileHTML`, `renderTOCDesktopHTML` заменяются на однострочные обертки поверх `views.TopNav`, `views.UIFooter`, `views.TOCMobile`, `views.TOCDesktop`. Ни одного `strings.Builder` с ручной склейкой HTML-тегов в `page_templates.go` не остается.
  - Удаляются мертвые `htmxJS` (строка 20) и `"baseCSS"` в `baseTemplateFuncs` (строки 23-25), а также `loginPageTmpl` (строка 49).
  - Добавляется `renderTempl(w http.ResponseWriter, ctx context.Context, status int, c templ.Component)` поверх `renderHTML` и `renderLoginPage(w http.ResponseWriter, ctx context.Context)` для всех неавторизованных ответов.
- Во всех 11 обработчиках (`action_pages.go`, `agents_page.go`, `architecture_page.go`, `decision_actions.go`, `events_page.go`, `inbox_page.go`, `review_page.go`, `specs_page.go`, `tasks_page.go`, `team_page.go`, `thread_page.go`) неавторизованный рендер переводится на `renderLoginPage(w, req.Context())`.
- В `internal/api/agents_page.go` удаляется `agentsPageTmpl`, а `handleGetAgentsHTML` собирает `views.AgentsPageData` и вызывает `renderTempl(w, ctx, http.StatusOK, views.AgentsPage(data, uiAssets.viewPaths()))`.
- Удаляются `internal/api/templates/login.html` и `internal/api/templates/agents.html`.

### Режимы отказов и безопасность

- **XSS-защита**: `templ` автоматически экранирует все текстовые узлы и значения атрибутов (`ActorName`, `ActorID`, `CSRFToken`, `AgentsState`, `TOC.Text`, `ActivitySummary`, `StatusNote`, `ConflictSummary`, `Branch`, `WorktreeKey`). Для динамических ссылок (`TaskPath`, `WaitingPagePath`, `AllURL` и др.) используется `templ.URL(...)`, который блокирует небезопасные схемы вроде `javascript:`. Для якорных ссылок TOC (`"#" + it.ID`) ID очищается/валидируется и передается безопасно.
- **Строгий CSP**: `templ` не генерирует inline `style="..."`. Все страницы по-прежнему отдаются через `renderHTML`, выставляющий `Content-Security-Policy: actionPageCSP`, `Cache-Control: no-store`, `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`.
- **Рассинхронизация `.templ` и `*_templ.go`**: сгенерированные `*_templ.go` коммитятся рядом с `.templ` и содержат заголовок генератора. Команда `go generate ./internal/api/views/...` детерминированно пересоздает их без diff при актуальном состоянии.
- **Откат**: благодаря сохранению `baseTemplateFuncs` и модульной замене только shell-функций и 2 страниц, откат сводится к revert коммита без миграций БД или API.

## Code Map

- `go.mod`, `go.sum` -- добавление прямой зависимости `github.com/a-h/templ`.
- `openspec/architecture.yaml` -- добавление `internal/api/views` в `components[id=api].packages`.
- `internal/api/views/types.go` -- экспортируемые структуры данных (`AssetPaths`, `NavShell`, `LayoutConfig`, `AgentCard`, `AgentsPageData`) и `//go:generate`.
- `internal/api/views/layout.templ`, `internal/api/views/layout_templ.go` -- `BaseLayout`, `TopNav`, `UIFooter`, `TOCMobile`, `TOCDesktop`.
- `internal/api/views/login.templ`, `internal/api/views/login_templ.go` -- `LoginPage` на `@BaseLayout`.
- `internal/api/views/agents.templ`, `internal/api/views/agents_templ.go` -- `AgentsPage` на `@BaseLayout`.
- `internal/api/ui_assets.go` -- метод `viewPaths() views.AssetPaths`.
- `internal/api/page_templates.go` -- делегирование `hubTopNavHTML`, `hubUIFooterHTML`, `renderTOCMobileHTML`, `renderTOCDesktopHTML` в `views.*`, добавление `renderTempl`/`renderLoginPage`, удаление мертвых `htmxJS`, `baseCSS`, `loginPageTmpl`.
- `internal/api/agents_page.go` -- перевод `handleGetAgentsHTML` на `views.AgentsPage`, удаление `agentsPageTmpl`.
- `internal/api/{action_pages,architecture_page,decision_actions,events_page,inbox_page,review_page,specs_page,tasks_page,team_page,thread_page}.go` -- замена `loginPageTmpl.Execute` на `renderLoginPage`.
- `internal/api/templates/login.html`, `internal/api/templates/agents.html` -- удаление замененных шаблонов.
- `internal/api/templ_ssr_test.go` -- модульные и HTTP-тесты всех компонентов `views.*`, экранирования XSS, паритета DOM/атрибутов, отсутствия inline `style=` и регрессии `LoginPage`/`AgentsPage`.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

## Verification Strategy

- `ctx agent spec validate --dir . --change adopt-templ-ssr-layout` -- валидация спецификации OpenSpec.
- `ctx agent arch check --dir .` -- проверка C3-границ `internal/api/views` в `openspec/architecture.yaml`.
- `go vet ./...` и `go test -race ./internal/api/...` -- проверка всех существующих UI-тестов (`editorial_ui_test.go`, `simplify_web_ui_test.go`, `rebrand_ctx_test.go`, `agents_page_test.go`, `ui_search_test.go`, `unified_hub_test.go`) и новых тестов `templ_ssr_test.go`.
- `go test -race ./...` -- полный прогон тестов репозитория.

# Design: Полное переписывание Web UI (`ui-v2-rewrite`)

## Architecture

### 1. Сборка ассетов (без Node.js)
- `internal/api/ui/input.css` -- входной файл Tailwind CSS v4 (`@import "tailwindcss";` + `@theme` токены + `@custom-variant dark` для `[data-theme="dark"]` и `prefers-color-scheme: dark` + стили `.prose`/markdown).
- `Makefile`: цели `make tools-ui` (скачивание standalone `tailwindcss` и `go install github.com/a-h/templ/cmd/templ`) и `make css` (`tailwindcss -i internal/api/ui/input.css -o internal/api/templates/styles.css --minify`).
- Vendored JS в `internal/api/templates/`:
  - `htmx.min.js` (уже есть)
  - `alpine.csp.min.js` (CSP-безопасная сборка Alpine.js без `unsafe-eval`!)
  - `ui_enhance.js` (компактный, ~300-400 строк: `Alpine.data(...)` контроллеры, SSE toast, `time[data-utc]`, `⌘K`, `j`/`k`/`/`).
- `internal/api/ui_assets.go`: раздача `/assets/alpine.<hash>.js` наряду с `htmx`, `styles`, `ui_enhance`.

### 2. Layout и дизайн-система (`internal/api/views/`)
- `layout.templ`:
  - `BaseLayout(title, active, shell, assets)` -> flex-оболочка `min-h-screen bg-bg text-text`:
    - Фиксированный левый `<aside class="w-60 ...">` (Sidebar) со всеми 8 разделами (`Входящие`, `Задачи`, `Предложения`, `Спецификации`, `Агенты`, `Архитектура`, `События`, `Команда`), кнопкой `⌘K`, профилем и темой внизу + мобильный drawer.
    - Основная область `<main class="flex-1 min-w-0">` с фиксированным контейнером `<div class="max-w-5xl mx-auto px-6 py-6">`.
- `components.templ`:
  - `PageHeader`, `FilterBar`, `ListContainer`, `ListRow`, `Badge`, `StatusDot`, `Banner`, `EmptyState`, `AsideCard`, `TOCMobile`, `TOCDesktop`, `CmdKDialog`, `SSEToast`.
- Страницы (`views/*.templ`):
  - Списки: `inbox.templ`, `tasks.templ`, `proposals.templ`, `specs.templ`, `agents.templ`, `architecture.templ`, `events.templ`, `team.templ`.
  - Детальные: `action_page.templ`, `review_page.templ`, `spec_detail.templ`, `thread.templ`, `login.templ`.

### 3. Хендлеры (`internal/api/`)
- Все SSR-хендлеры переводятся с `html/template` на прямой рендер `views.<Page>(...).Render(ctx, w)` с сохранением существующих view-моделей, URL, CSRF, ACL и CSP.
- Старые `internal/api/templates/*.html` удаляются.

## Code Map

- `Makefile` -- цели `tools-ui`, `css`, `templ`.
- `internal/api/ui/input.css` -- Tailwind CSS v4 токены и слои.
- `internal/api/templates/alpine.csp.min.js` -- vendored CSP-safe Alpine.js.
- `internal/api/templates/styles.css` -- скомпилированный Tailwind CSS.
- `internal/api/templates/ui_enhance.js` -- тонкий JS-слой (Alpine data, SSE, `⌘K`, `time[data-utc]`).
- `internal/api/ui_assets.go` -- регистрация `alpine.csp.min.js`.
- `internal/api/views/*.templ` (+ `*_templ.go`) -- все 14 страниц и дизайн-система.
- `internal/api/*_page.go`, `page_templates.go` -- рендер через `templ` вместо `html/template`.

## Spec Change Log

<!-- Append-only -->

## Review Triage Log

<!-- Append-only -->

## Verification Strategy

- `make css && templ generate -path internal/api/views`
- `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`)
- `ctx agent arch check --dir .`

## Review Triage Log

- Independent review (Blind Hunter + Edge Case Hunter) completed against baseline `095e6535147878c99caa5721aacd557307a5a5c9`.
- **Fixed [Major]**: `StatePill` argument order in `internal/api/views/card.templ` so `/agents` displays localized status labels instead of tone names.
- **Fixed [Major]**: Login error banner `#login-error` class toggle in `internal/api/views/types.go` (`tg-hidden` -> `hidden`).
- **Fixed [Minor]**: Static `tocIndentClass` helper in `internal/api/views/layout.templ` for Tailwind v4 JIT scanning.
- **Fixed [Minor]**: Added `@media (prefers-color-scheme: dark)` `.chroma` syntax-highlighting overrides in `internal/api/ui/input.css`.
- **Fixed [Minor]**: Added `max-w-[220px]` truncation on `BreadcrumbTitle` and `x-on:keydown.escape.window="close"` on mobile sidebar drawer in `internal/api/views/nav.templ`.
- **Verified**: `make check` (`go vet ./...`, `go test -race ./...`, `ctx spec validate`) and `ctx agent arch check --dir .` pass with exit code 0.

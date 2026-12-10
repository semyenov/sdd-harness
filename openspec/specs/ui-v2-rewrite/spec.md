# Spec Delta: ui-v2-rewrite

## Requirements

### Requirement: Новый стек Web UI без Node.js (Go templ + Tailwind CSS v4 standalone + HTMX + Alpine.js CSP)
All 14 Web UI pages MUST be rendered via typed Go `templ` components in `internal/api/views/`, styled with Tailwind CSS v4 compiled via the standalone CLI into `internal/api/templates/styles.css`, and enhanced with vendored HTMX and CSP-safe Alpine.js (`alpine.csp.min.js`) without introducing Node.js, npm, Bun, TypeScript, or relaxing CSP `script-src`.

#### Scenario: Все страницы рендерятся через templ и используют Tailwind + Alpine CSP
- GIVEN сервер `ctx-serve` запущен
- WHEN пользователь запрашивает любую из 14 страниц Web UI (`/login`, `/inbox`, `/tasks`, `/proposals`, `/specs`, `/agents`, `/architecture`, `/events`, `/team`, `/pages/{id}`, `/reviews/{id}`, `/tasks/{id}`, `/specs/{slug}`)
- THEN сервер возвращает HTTP 200 с HTML, отрендеренным через `templ`, с подключенными `/assets/styles.<hash>.css`, `/assets/htmx.<hash>.js`, `/assets/alpine.<hash>.js` и `/assets/ui_enhance.<hash>.js` без нарушения CSP

### Requirement: Фиксированный левый Sidebar, fixed container и плотные списки в стиле GitHub
Authenticated Web UI pages MUST render a fixed left sidebar (`w-60` on desktop, slide-over drawer on mobile) showing all 8 navigation sections directly with right-aligned counters, a `⌘K`/`Ctrl+K` trigger, and bottom user/theme controls, paired with a centered fixed-width content container (`max-w-5xl`) and dense bordered list rows.

#### Scenario: Sidebar отображает все 8 разделов, а контент ограничен fixed container
- GIVEN авторизованный пользователь открывает любую списковую страницу (`/inbox`, `/tasks`, `/proposals`, `/specs`, `/agents`, `/architecture`, `/events`, `/team`)
- WHEN страница рендерится
- THEN в левом sidebar присутствуют прямые ссылки на все 8 разделов без выпадающего меню «Еще», а основной контент обернут в фиксированный контейнер `max-w-5xl`

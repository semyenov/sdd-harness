# Design: Унификация всех страниц Web UI (`unify-web-ui-pages`)

## Architecture

Изменение затрагивает исключительно presentation-слой `internal/api` (Go `html/template`, `templ`-компоненты и CSS-стили `internal/api/templates/styles.css`) и соответствующие view-модели в Go-хендлерах (только добавление/проброс уже имеющихся полей, например `CreatedAtUTC` / `UpdatedAtUTC` и текста kicker, без изменения store/HTTP-контрактов).

Ключевые инварианты унификации:
1. **Единая шапка `<header class="tg-page-head">`:**
   - Списковые страницы (`/inbox`, `/tasks`, `/proposals`, `/specs`, `/events`, `/team`, `/agents`, `/architecture`): `<header class="tg-page-head">` -> `<div class="tg-kicker"><span class="tg-status-inline accent"><span class="tg-dot tg-dot-accent" aria-hidden="true"></span>...</span></div>` -> `<h1 class="tg-title">` -> `<p class="tg-subtitle">`.
   - Детальные страницы (`/p/{id}`, `/r/{id}`, `/t/{id}`, `/s/{slug}`): `<header class="tg-page-head tg-detail-head">` внутри `.tg-main-col`, содержащая `div.tg-kicker` (с back-link) и `h1.tg-title`.
   - Все страницы имеют `<title>... — CTX</title>`.
   - Детальные страницы чекпоинтов/ревью (`/p/{id}`, `/r/{id}`) используют back-link `&larr; Входящие` и `topNavShell "inbox" .Shell`.
2. **Единые фильтры, табы и empty-states:**
   - Кнопка сброса поиска везде называется `Сбросить`.
   - Счетчики в табах оформляются через `<span class="tg-tab-count">N</span>`.
   - Пустые состояния оформляются через `div.tg-banner.neutral`, а ссылки сброса/действия в них используют `hx-boost="true"` с таргетом на соответствующий `#<page>-region`.
   - Баннеры ошибок используют единый класс `tg-banner error`.
   - Стрелки действий в HTML-разметке используют `&rarr;`.
3. **Единая локализация времени (`time[data-utc]`):**
   - Во view-моделях списков (`inbox`, `proposals`, `specs`, `events`) рядом с отформатированной строкой передается `UpdatedAtUTC` / `CreatedAtUTC` (RFC3339).
   - Шаблоны рендерят `<time class="tg-card-time" data-utc="{{...}}" title="{{...}}">{{...}}</time>`, что автоматически подхватывается существующим `ui_enhance.js`.
4. **Устранение инлайн-стилей и HTMX-консистентность:**
   - Все инлайн `style="..."` из `action_page.html`, `review_page.html`, `spec_detail.html`, `thread.html` заменяются на семантические или utility-классы в `styles.css`.
   - В `architecture.html` оборачиваем фильтры и контент в `<div id="architecture-region">` и настраиваем `hx-boost="true" hx-target="#architecture-region" hx-select="#architecture-region" hx-swap="outerHTML"`.

## Code Map

- `internal/api/templates/inbox.html` -- унификация текста сброса поиска (`Сбросить`), `hx-boost` в empty-state, `<time class="tg-card-time" data-utc="...">`.
- `internal/api/templates/proposals.html` -- добавление `tg-kicker`, `<time class="tg-card-time" data-utc="...">`.
- `internal/api/templates/specs.html` -- добавление `tg-kicker`, `<time class="tg-card-time" data-utc="...">`.
- `internal/api/templates/events.html` -- добавление `tg-kicker`, `Сбросить` + `hx-boost` в empty-state, `<time class="tg-card-time" data-utc="...">`.
- `internal/api/templates/architecture.html` -- добавление `tg-kicker` и `#architecture-region` для таргетного HTMX swap.
- `internal/api/templates/team.html` -- замена `tg-banner danger` на `tg-banner error`.
- `internal/api/templates/action_page.html` -- `<header class="tg-page-head tg-detail-head">`, `topNavShell "inbox" .Shell`, `&larr; Входящие`, `&rarr;` вместо `->`, удаление инлайн `style="..."`.
- `internal/api/templates/review_page.html` -- `<title>... — CTX</title>`, `<header class="tg-page-head tg-detail-head">`, `topNavShell "inbox" .Shell`, `&larr; Входящие`, `&rarr;`, `div.tg-banner.neutral` для пустых состояний, удаление инлайн `style="..."`.
- `internal/api/templates/spec_detail.html` -- `<title>... — CTX</title>`, `<header class="tg-page-head tg-detail-head">`, удаление инлайн `style="..."`.
- `internal/api/templates/thread.html` -- `<header class="tg-page-head tg-detail-head">`, `<span class="tg-tab-count">` в табах, удаление инлайн `style="..."`.
- `internal/api/views/agents.templ` (+ `agents_templ.go`) -- замена `tg-banner danger` на `tg-banner error`.
- `internal/api/templates/styles.css` -- классы, заменяющие удаленные инлайн-стили, и стили `.tg-detail-head`.
- `internal/api/*.go` (хендлеры списков `inbox`, `proposals`, `specs`, `events`) -- проброс `UTC` timestamp (RFC3339) во view-модели, если поля еще нет.
- `internal/api/unify_web_ui_test.go` (или обновление существующих UI-тестов) -- автоматическая проверка всех инвариантов.

## Spec Change Log

<!-- Append-only: фиксируйте уточнения по bad_spec здесь -->

## Review Triage Log

- 2026-12-09 (pass 1, blind+edge): `intent_gap=0`, `bad_spec=0`, `patch=3` (medium: 1, low: 2), `defer=0`, `reject=1` (low).
  - `addressed_findings`:
    - `review_page.html:214,289-291` (`blind+edge`, `patch`, medium): добавлен `keyRow.classList.remove("tg-is-hidden")` при показе `#browser-key-row`.
    - `styles.css:4381` (`blind`, `patch`, low): добавлен `.tg-btn-full { width: 100%; }` для кнопки в `spec_detail.html`.
    - `review_page.html:399,444` (`edge`, `patch`, low): заменены ASCII `->` в JS `textContent` на `\u2192`.
  - `rejected`: `styles.css:4307-4309` (`.tg-page-head .tg-kicker { display: none; }` сохранено намеренно по `web-ui-visual-audit-polish`; для детальных страниц добавлен `.tg-detail-head .tg-kicker { display: flex; }`).

## Verification Strategy

- Автоматизированные Go-тесты в `internal/api/` проверяют рендер всех 14 страниц:
  - наличие `<title>... — CTX</title>`, `<header class="tg-page-head">` и `tg-kicker` на списках;
  - `active` на пункте «Входящие» и `&larr; Входящие` на `/p/{id}` и `/r/{id}`;
  - отсутствие инлайн `style="` в `action_page.html`, `review_page.html`, `spec_detail.html`, `thread.html`;
  - наличие `<time class="tg-card-time" data-utc="` на списках, `tg-banner neutral` в пустых состояниях `review_page.html`, `tg-banner error` (без `tg-banner danger`), `tg-tab-count` в `thread.html`, `#architecture-region` в `architecture.html`, `&rarr;` вместо `->`.
- Полная проверка проекта: `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) и `ctx agent arch check --dir .`.

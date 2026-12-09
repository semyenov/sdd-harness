# Capability: ui-compact-chrome-and-details

## ADDED Requirements

### Requirement: Компактные Header-ы (навбар, шапка страницы, заголовок `.tg-ucard`) и унифицированные `32px` тулбары и empty states
The CTX Web UI stylesheet (`internal/api/templates/styles.css`) SHALL render a compact sticky top navigation bar (`.tg-topnav` with `padding: 6px 20px`), a compact page header (`.tg-page-head` with `h1.tg-title` capped at `24px` and reduced vertical spacing), denser universal cards (`.tg-ucard-head` `padding: 7px 16px`, `.tg-ucard-body` `padding: 12px 16px`, `.tg-ucard-foot` `padding: 7px 16px`), unified `32px` filter/search controls (`.tg-tabs`, `.tg-search-bar input.tg-input`, `.tg-btn.tg-btn-search`), and structured dashed-border empty-state cards inside list containers while maintaining Soft-UI invariants (no directional left borders, no inline `style=""` attributes, flat `box-shadow: none` at rest).

#### Scenario: CSS задает компактные размеры навбара, `.tg-ucard`, `32px` табов и карточное оформление пустых состояний без нарушения Soft-UI
- **GIVEN** запущенный `ctx-serve` с встроенным `styles.css`
- **WHEN** клиент загружает таблицу стилей `styles.css` и открывает пустой список `/agents`
- **THEN** `.tg-topnav` содержит `padding: 6px 20px;`, `.tg-tabs` содержит `min-height: 32px;`, `.tg-ucard-head` содержит `padding: 7px 16px;`, таблица стилей содержит оформление empty-state с `dashed` рамкой и не содержит `border-left` полос.

### Requirement: Единая структурированная грамматика для детальных страниц (`/t/{id}`, `/p/{id}`, `/r/{id}`, `/s/{slug}`) и `/team`
Detail pages (`/t/{id}`, `/p/{id}`, `/r/{id}`, `/s/{slug}`) and `/team` SHALL align with the `.tg-ucard` visual language: sidebar panels (`.tg-aside-card`) SHALL use a `1px solid var(--border)` frame with structured `.tg-aside-head` and `.tg-aside-body` sections; `/t/{id}` SHALL render `#task-active-agent` rows and `.tg-doc-card` items using `.tg-ucard` bands and `.tg-msg` entries with distinct header and body bands; `/team` SHALL render the member creation panel (`.tg-team-add-panel`) with `.tg-ucard-head`, `.tg-ucard-body`, and `.tg-ucard-foot` bands while preserving all existing ACL, CSRF, and HTMX invariants.

#### Scenario: Детальные страницы и `/team` рендерят структурированные `.tg-aside-head`, `.tg-ucard` блоки и не содержат inline-стилей
- **GIVEN** задача с активным агентом, страницей действия, сообщением в треде, утвержденной спецификацией и админ-сессия на `/team`
- **WHEN** авторизованный пользователь открывает `/t/{id}`, `/p/{id}`, `/s/{slug}` и `/team`
- **THEN** `/t/{id}` рендерит `#task-active-agent` и `.tg-doc-card` с `.tg-ucard-head`/`.tg-ucard-body` и `.tg-aside-head`, `/p/{id}` и `/s/{slug}` рендерят `.tg-aside-head`/`.tg-aside-body`, `/team` рендерит `.tg-team-add-panel` с `.tg-ucard-head`/`.tg-ucard-foot`, и ни одна из страниц не содержит `style=""`.

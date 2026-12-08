# Capability: action-pages

## ADDED Requirements

### Requirement: Иерархия поверхностей, токены фокуса и теплая темная палитра в чистом CSS Go SSR
`control-plane` SHALL define semantic surface, focus, and highlight CSS custom properties (`--surface-elevated`, `--ring`, `--inset-highlight`) consistently across `:root` (light theme), `@media (prefers-color-scheme: dark)` (`:root:not([data-theme="light"])`), and `:root[data-theme="dark"]` inside `internal/api/templates/styles.css`, providing a layered warm dark palette (`--bg`, `--card`, `--surface`, `--surface-hover`, `--border`, `--border-strong`) with WCAG AA text contrast and zero external asset URLs, `data:image/`, `@import`, or undefined `var(--warn)` references.

#### Scenario: Семантические токены поверхностей и фокуса согласованы в светлой, темной и системной темах
- **GIVEN** встроенный ассет `styles.css`, раздаваемый сервером по версионированному маршруту `/assets/styles.<hash>.css`
- **WHEN** клиент запрашивает `GET /assets/styles.<hash>.css`
- **THEN** блоки `:root`, `@media (prefers-color-scheme: dark)` (`:root:not([data-theme="light"])`) и `:root[data-theme="dark"]` определяют `--surface-elevated`, `--ring` (`0 0 0 3px var(--accent-soft)`) и `--inset-highlight`, темная палитра задает выраженную иерархию `--bg` / `--card` / `--surface` / `--surface-elevated`, сохранены токены `--space-1`..`--space-8` и `[hidden] { display: none; }`, а в CSS отсутствуют `http://`, `https://`, `data:image/`, `@import` и `var(--warn)`.

### Requirement: Утонченные кнопки, поля ввода, селекты и сегментные табы с мягким фокус-кольцом
`styles.css` SHALL style `.tg-btn` (primary, `.secondary`, `.danger`), form inputs (`.tg-input`, `.tg-select`, `.tg-comment`), and segmented tabs (`.tg-tabs`, `.tg-tab`, `.tg-tab.active`) with subtle tactile depth (`--inset-highlight`), calm resting borders, soft focus rings (`--ring`) on `:focus-visible` / `:focus`, restrained `:active` press feedback (`transform: translateY(0.5px)`), and recessed tab tracks with elevated active tabs while preserving existing toolbar heights (`36px` / `28px`) and layout contracts.

#### Scenario: Кнопки, поля ввода и сегментные табы сохраняют тактильный отклик и контрактную калибровку тулбара
- **GIVEN** Go SSR страницы с кнопками `.tg-btn`, полями `.tg-input`/`.tg-select`/`.tg-comment` и вкладками `.tg-tabs`/`.tg-tab`
- **WHEN** браузер загружает `styles.css`
- **THEN** `.tg-btn` использует верхний блик, `transform: translateY(0.5px)` на `:active` и `--ring` на `:focus-visible`, поля `.tg-input`/`.tg-select`/`.tg-comment` используют `--card`, `--accent-border` и `--ring` при фокусе, `.tg-tabs` рендерится как утопленный трек с `--surface` и приподнятой `.tg-tab.active` на `--card`/`--surface-elevated` с `--shadow-sm`, при этом сохраняются высоты `36px` (`.tg-tabs`, `.tg-search-bar input.tg-input`, `.tg-btn.tg-btn-search`) и `28px` (`.tg-tab`, `.tg-chip`).

### Requirement: Единая тактильная глубина карточек, баннеров, Markdown и поддержка `prefers-reduced-motion`
`styles.css` SHALL apply unified tactile card styling across `.tg-mail-item`, `.tg-agent-card`, `.tg-doc-card`, and `.tg-aside-card` with restrained left priority stripes (`gate-l3`, `is-waiting`, `is-conflict`) and calm hover states (without `--shadow-md` on `.tg-mail-item:hover`), SHALL render left accent borders on `.tg-banner` variants (`ok`/default, `neutral`, `warn`, `error`/`danger`), SHALL enhance Markdown readability in `.tg-body` (tables with `--surface` header, subtle row-hover, and horizontal rules only; `blockquote` with soft accent left border and `--surface` fill; `.tg-codeblock` with refined `--code-head` and `.tg-copy-btn`), and SHALL disable `transform` transitions and active press motion under `@media (prefers-reduced-motion: reduce)`.

#### Scenario: Карточки, баннеры и Markdown оформлены в единой системе без нарушения существующих CSS-контрактов
- **GIVEN** Go SSR страницы списков (`/inbox`, `/tasks`, `/agents`, `/proposals`, `/specs`) и чтения (`/p/{id}`, `/t/{id}`, `/s/{slug}`, `/r/{id}`)
- **WHEN** браузер применяет `styles.css` в обычном режиме и при `@media (prefers-reduced-motion: reduce)`
- **THEN** `.tg-mail-item`, `.tg-agent-card`, `.tg-doc-card` и `.tg-aside-card` используют единую глубину поверхности с `--inset-highlight` (при этом `.tg-mail-item:hover` сохраняет `var(--shadow-sm)` без `var(--shadow-md)` и `.tg-agent-actions` объявлен ровно один раз), `.tg-banner` имеет левую акцентную полосу для всех статусов, таблицы `.tg-body table` имеют шапку `--surface` и мягкий row-hover без вертикальных границ, `blockquote` и `.tg-codeblock` сохраняют четкую иерархию, а блок `@media (prefers-reduced-motion: reduce)` отключает `transform`-переходы и `:active` смещение кнопок.

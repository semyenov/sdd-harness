# Capability: action-pages

## MODIFIED Requirements

### Requirement: Единая тактильная глубина карточек, баннеров, Markdown и поддержка `prefers-reduced-motion`
The SSR UI SHALL convey status with text and surfaces. Cards, banners, warnings, quotes, nested messages and validation errors MUST have no decorative single-edge accent, including shadow or pseudo-element equivalents. Empty inbox states SHALL appear on the list background without a surrounding card or shadow. Markdown tables and code blocks SHALL remain legible and reduced motion SHALL disable press motion.

#### Scenario: Статусы и пустые состояния
- **GIVEN** входящие с пустым ожиданием, предупреждение, конфликт агента, цитата и вложенное сообщение
- **WHEN** открыта светлая или темная тема
- **THEN** каждый блок сохраняет различимый смысл без боковой полосы, пустое ожидание отображается без рамки, а существующие ссылки на активность доступны.

### Requirement: Утонченные кнопки, поля ввода, селекты и сегментные табы с мягким фокус-кольцом
Toolbar controls SHALL retain the existing 36px/28px calibration and visible keyboard focus. Active tabs SHALL use a tinted fill and stronger text. Inputs and buttons SHALL expose default, focused and disabled states where applicable.

#### Scenario: Навигация с клавиатуры
- **GIVEN** строка поиска, переключатель и кнопки формы
- **WHEN** пользователь переходит между ними клавишей Tab
- **THEN** фокус виден по периметру, выбранная вкладка различима и при перемещении фокуса, подписи действий доступны.

### Requirement: Единая горизонтальная сетка 1240px, шкала вертикального ритма 4px/8px и калибровка контролов тулбара в Go SSR UI
When `control-plane` serves the embedded `styles.css` (`/assets/styles.<hash>.css`) and renders Go SSR list and detail pages (`/inbox`, `/tasks`, `/agents`, `/proposals`, `/specs`, `/events`, `/team`, `/p/{id}`, `/t/{id}`, `/s/{slug}`, `/r/{id}`, `/review/{id}`), it SHALL define a 4px/8px spacing token scale in `:root` (`--space-1: 4px`, `--space-2: 8px`, `--space-3: 12px`, `--space-4: 16px`, `--space-5: 20px`, `--space-6: 24px`, `--space-8: 32px`), SHALL align `main.tg-shell` horizontally with `.tg-topnav` on a unified `1240px` grid (`max-width: 1240px` and `20px` / `var(--space-5)` inline padding) while preserving comfortable reading width in `.tg-split` (`grid-template-columns: minmax(0, 1fr) minmax(268px, 300px)`) and `max-width: 72ch` for prose and subtitles, SHALL apply `--space-*` tokens across `main.tg-shell` (`padding-top: var(--space-5)`), `.tg-page-head`, `.tg-filters-stack`, `.tg-mail-list` and `.tg-agents-cards` (`gap: var(--space-3)`), `.tg-inbox-zone + .tg-inbox-zone` (`margin-top: var(--space-6)`), `.tg-body` (`h2`, `h3`, `p`, `.tg-codeblock`), and `.tg-kv` (`gap: var(--space-2)`), SHALL unify the optical height of primary toolbar controls to `36px` (`.tg-tabs`, `.tg-search-bar input.tg-input`, `.tg-btn.tg-btn-search`) and secondary filter chips `.tg-chip` to `28px` with `align-items: center`, SHALL use a restrained editorial hover on `.tg-mail-item:hover` (tinted background without elevation), SHALL keep a single non-duplicated `.tg-agent-actions` CSS rule, and SHALL remain pure CSS without external URLs or `data:image/`.

#### Scenario: Единая сетка 1240px, токены 4px/8px, высота контролов 36px/28px и чистый CSS без дубля `.tg-agent-actions`
- **GIVEN** встроенная таблица стилей `styles.css`, обслуживаемая `control-plane` по `/assets/styles.<hash>.css`
- **WHEN** клиент загружает `/assets/styles.<hash>.css` и проверяет CSS-блоки дизайн-системы
- **THEN** в `:root` объявлены токены `--space-1: 4px`, `--space-2: 8px`, `--space-3: 12px`, `--space-4: 16px`, `--space-5: 20px`, `--space-6: 24px`, `--space-8: 32px`; `main.tg-shell` и `.tg-topnav` выровнены по `max-width: 1240px` и горизонтальным полям `20px` (`var(--space-5)`); `.tg-split` использует `grid-template-columns: minmax(0, 1fr) minmax(268px, 300px)` и проза/подзаголовки ограничены `max-width: 72ch`; `.tg-mail-list` и `.tg-agents-cards` используют `gap: var(--space-3)`, `.tg-inbox-zone + .tg-inbox-zone` использует `margin-top: var(--space-6)`, `.tg-kv` использует `gap: var(--space-2)`; `.tg-tabs`, `.tg-search-bar input.tg-input` и `.tg-btn.tg-btn-search` приведены к высоте `36px`, а `.tg-chip` к `28px`; `.tg-mail-item:hover` использует фон `var(--surface-hover)` без тени; селектор `.tg-agent-actions {` встречается в `styles.css` ровно один раз; внешние URL и `data:image/` отсутствуют.

### Requirement: Компактная шапка списочных страниц без дублирования профиля и вертикальный баланс страниц чтения
When an authenticated user opens any Go SSR list page (`/inbox`, `/tasks`, `/agents`, `/proposals`, `/specs`, `/events`, `/team`) or reading page (`/p/{id}`, `/t/{id}`, `/s/{slug}`, `/r/{id}`, `/review/{id}`), `control-plane` SHALL render a compact `.tg-page-head` (`margin-bottom: var(--space-4)`) with moderated heading scale `.tg-page-head h1.tg-title` (`clamp(24px, 2.2vw, 32px)`, `line-height: 1.25`, `margin-bottom: var(--space-1)`), SHALL omit duplicate `ActorName (ActorID)` text from `.tg-kicker` on all 7 list pages (while keeping user identity in `.tg-prefs-btn` and `#tg-prefs-popover` and strictly preserving `#inbox-selection-kicker` and all `hx-select-oob` anchors on `/inbox`), SHALL emit zero inline `style="..."` attributes across list pages (including `/events`), and SHALL calibrate reading pages with `html { scroll-padding-top: 72px; }`, `.tg-aside { top: 68px; }`, and sufficient bottom padding (`padding-bottom: 96px`) when `.tg-action-dock` is present (`main.tg-shell:has(.tg-action-dock)`) so the sticky dock does not overlap `.tg-footer`.

#### Scenario: Компактная шапка 7 списочных страниц без дубля профиля и inline-стилей с сохранением `#inbox-selection-kicker`
- **GIVEN** авторизованный по cookie `sdd_session` пользователь `admin-1` (`"Lead"`) в `control-plane`
- **WHEN** пользователь открывает `GET /inbox`, `GET /tasks`, `GET /agents`, `GET /proposals`, `GET /specs`, `GET /events` и `GET /team`
- **THEN** ни один `.tg-kicker` внутри `.tg-page-head` на этих 7 страницах не дублирует `Lead (<code>admin-1</code>)`, на `/inbox` сохраняются `<span id="inbox-selection-kicker"` и все `hx-select-oob` якоря (включая `#inbox-selection-kicker`), в HTML всех 7 списочных страниц (включая `/events`) отсутствуют inline-атрибуты `style="..."`, а `styles.css` задает для `.tg-page-head` отступ `margin-bottom: var(--space-4)` и для `.tg-page-head h1.tg-title` размер `clamp(24px, 2.2vw, 32px)` и `line-height: 1.25`.

#### Scenario: Калибровка sticky-панели, якорной прокрутки и нижнего запаса под `.tg-action-dock` на страницах чтения
- **GIVEN** опубликованные страницы чтения `/p/{id}`, `/t/{id}`, `/s/{slug}` и `/r/{id}` (и `/review/{id}`) и таблица стилей `styles.css`
- **WHEN** авторизованный пользователь открывает страницы чтения и загружает `/assets/styles.<hash>.css`
- **THEN** в `styles.css` заданы `scroll-padding-top: 72px;` в `html`, `top: 68px;` в `.tg-aside` и `padding-bottom: 96px;` в `main.tg-shell:has(.tg-action-dock)`, а на `/p/{id}` и `/r/{id}` сохраняются `.tg-split`, `.tg-aside`, `.tg-footer` и `.tg-action-dock` без нарушения CSP и контракта однострочной `.tg-topnav`.

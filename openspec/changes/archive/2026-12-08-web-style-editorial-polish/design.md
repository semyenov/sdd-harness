# Design: web-style-editorial-polish

## Architecture

Изменение выполняется строго на уровне встроенной таблицы стилей Go SSR (`internal/api/templates/styles.css`, раздается через `embed.FS` по версионированному маршруту `/assets/styles.<hash>.css`) без модификации HTML-шаблонов и Go-обработчиков. Благодаря content-hash версионированию ассетов браузеры и `hx-boost` автоматически подхватывают обновленные стили.

### 1. Токены поверхностей, фокуса и темной темы (`:root`, `prefers-color-scheme: dark`, `[data-theme="dark"]`)

- В `:root` (светлая тема) добавляются семантические токены:
  - `--surface-elevated: #ffffff;` -- приподнятая поверхность для активных вкладок, поповеров и акцентных карточек;
  - `--ring: 0 0 0 3px var(--accent-soft);` -- единое мягкое фокус-кольцо для интерактивных элементов;
  - `--inset-highlight: inset 0 1px 0 rgba(255, 255, 255, 0.72);` -- тонкий 1px верхний блик на карточках и кнопках.
- В обоих блоках темной темы (`@media (prefers-color-scheme: dark) { :root:not([data-theme="light"]) }` и `:root[data-theme="dark"]`) синхронно задаются:
  - более глубокая и теплая иерархия поверхностей без "черных дыр": `--bg: #161615`, `--card: #1e1e1c`, `--surface: #262623`, `--surface-hover: #2f2f2b`, `--surface-elevated: #282825`, `--header-bg: rgba(22, 22, 21, 0.86)`;
  - уточненные границы для читаемого разделения слоев: `--border: rgba(255, 255, 255, 0.10)`, `--border-strong: rgba(255, 255, 255, 0.19)`;
  - темные токены фокуса и блика: `--ring: 0 0 0 3px var(--accent-soft)`, `--inset-highlight: inset 0 1px 0 rgba(255, 255, 255, 0.06)`.
- Все существующие токены (`--space-1`..`--space-8`, `--warn-bg`/`--warn-border`/`--warn-text`/`--warn-dot`, `--hl-*`) сохраняются без переименований; `var(--warn)` не используется.

### 2. Кнопки, поля ввода, селекты и сегментные табы

- **Кнопки (`button.tg-btn, a.tg-btn`)**:
  - Primary / `.secondary` / `.danger` получают тонкий верхний блик (`box-shadow: var(--shadow-sm), var(--inset-highlight)` или `inset 0 1px 0 rgba(255, 255, 255, 0.18)` для цветных кнопок), мягкие переходы `background`, `border-color`, `box-shadow`, `transform`.
  - Тактильное нажатие `:active` использует `transform: translateY(0.5px)` (отключается для `:disabled` и внутри `@media (prefers-reduced-motion: reduce)`).
  - На `:focus-visible` применяется `outline: none; box-shadow: var(--ring);` с сохранением контрастной границы.
  - Размеры `.tg-btn.tg-btn-search` (`height: 36px; align-items: center;`) и модификаторы `.tg-btn-sm` / `.tg-btn-xs` / `.tg-btn-block` сохраняются.
- **Инпуты, селекты и текстовые поля (`textarea.tg-comment, input.tg-input, select.tg-select`)**:
  - Чистая поверхность `background: var(--card)`, спокойная базовая рамка `border: 1px solid var(--border)` с мягким усилением на `:hover` (`border-color: var(--border-strong)`).
  - При `:focus` / `:focus-visible`: `outline: none; border-color: var(--accent-border); box-shadow: var(--ring);`.
  - Высота `.tg-search-bar input.tg-input` (`height: 36px;`) сохраняется.
- **Сегментные табы (`.tg-tabs`, `.tg-tab`, `.tg-tab.active`) и чипы (`.tg-chip`)**:
  - `.tg-tabs` оформляется как аккуратный утопленный трек (`background: var(--surface)`, `border: 1px solid var(--border)`, легкий внутренний контур `box-shadow: inset 0 1px 2px rgba(28, 25, 23, 0.04)`).
  - Неактивная вкладка `.tg-tab:hover:not(.active)` получает мягкую подсветку фона `background: var(--surface-hover)` и цвет `--text-strong`.
  - Активная вкладка `.tg-tab.active` поднимается на `--surface-elevated` / `--card` с тонкой рамкой `var(--border)` и тенью `var(--shadow-sm), var(--inset-highlight)`.
  - Все контрактные свойства (`.tg-tabs` `min-height: 36px; align-items: center;`, `.tg-tab` `min-height: 28px; display: inline-flex; align-items: center;`, `.tg-chip` `min-height: 28px; display: inline-flex; align-items: center;`, отсутствие `margin-left:` в `.tg-tab-count`) сохраняются строго.

### 3. Карточки, баннеры и боковая панель

- **Карточки (`.tg-mail-item`, `.tg-agent-card`, `.tg-doc-card`, `.tg-aside-card`)**:
  - Единая тактильная глубина: `background: var(--card)`, `border: 1px solid var(--border)`, `box-shadow: var(--shadow-sm), var(--inset-highlight)` (в `.tg-mail-item:hover` строго сохраняются `border-color: var(--border-strong);` и `box-shadow: var(--shadow-sm);` без `--shadow-md` для соответствия `TestWebDesignVerticalRhythmAndGridCalibration`).
  - Сдержанная полоса приоритета слева на `.tg-mail-item.gate-l3` (`border-left: 3px solid var(--danger)` или `4px`), `.tg-agent-card.is-waiting` (`border-left: 3px solid var(--warn-dot)` или `4px`), `.tg-agent-card.is-conflict` (`border-left: 3px solid var(--danger)` или `4px`).
  - Четкое визуальное отделение заголовка карточки (`.tg-mail-title`, `.tg-doc-title`), мета-строки (`.tg-card-eyebrow`, `.tg-mail-meta`) и футера (`.tg-card-footer`) за счет типографического контраста и деликатных разделителей `var(--border)`.
  - Количество блоков `.tg-agent-actions {` в `styles.css` остается ровно 1.
- **Баннеры (`.tg-banner`)**:
  - Аккуратная левая акцентная полоса (`border-left-width: 3px;`) с семантическим цветом:
    - по умолчанию / `.ok`: `border-left-color: var(--ok-dot);`
    - `.neutral`: `border-left-color: var(--border-strong);`
    - `.warn`: `border-left-color: var(--warn-dot);`
    - `.error`, `.danger`: `border-left-color: var(--danger);`
  - Сбалансированный контраст текста и фона в светлой и темной темах.

### 4. Читаемость Markdown (`.tg-body`), таблиц, цитат и блоков кода

- **Таблицы (`.tg-table-wrap`, `.tg-body table`)**:
  - Тонкая шапка `th` (`background: var(--surface)`, `border-bottom: 1px solid var(--border-strong)`), четкие горизонтальные линии `td` без вертикальной "решетки", мягкий hover по строкам (`tbody tr:hover td { background: var(--surface); }`) с плавным `transition`.
- **Цитаты (`.tg-body blockquote`)**:
  - Мягкая акцентная левая полоса (`border-left: 3px solid var(--accent-border)`), легкая подложка `background: var(--surface)`, читаемый контраст текста (`color: var(--text)` с чуть приглушенным оттенком или `var(--text)` по WCAG AA) и комфортные внутренние отступы.
- **Блоки кода (`.tg-codeblock`, `.tg-codehead`, `.tg-copy-btn`)**:
  - Тонкая рамка `var(--border)`, мягкая тень `var(--shadow-sm)`, аккуратная шапка `--code-head` и утонченная кнопка `.tg-copy-btn` с `--inset-highlight`, hover на `--surface-hover` и фокусом `--ring`.
  - Сохраняются все контрактные правила `.tg-body`, `.tg-codeblock { margin: var(--space-4) 0; }` и селектор ширины чтения `max-width: 72ch`.

### 5. Микро-интеракции, доступность и инварианты

- Единый `:focus-visible` стиль для ссылок, кнопок, инпутов, табов, чипов и интерактивных элементов управления; на контролах с фокус-кольцом применяется `box-shadow: var(--ring)` без резкого системного прямоугольника, при сохранении явной клавиатурной индикации.
- Глобальное правило `[hidden] { display: none; }` (при сохранении специфичных `[hidden]` правил) гарантирует скрытие служебных элементов.
- Блок `@media (prefers-reduced-motion: reduce)` отключает `transform`-переходы и `:active` смещение кнопок (`transform: none`), а также анимации индикаторов.

## Code Map

- `internal/api/templates/styles.css` -- обновление токенов тем (`--surface-elevated`, `--ring`, `--inset-highlight`, темная палитра), стилей кнопок/инпутов/табов/карточек/баннеров/Markdown и правил `:focus-visible` + `prefers-reduced-motion`.
- `internal/api/editorial_ui_test.go` -- добавление автотеста `TestWebStyleEditorialPolishCSSContracts`, проверяющего новые токены (в light, `prefers-color-scheme: dark` и `[data-theme="dark"]`), правила кнопок/инпутов/табов/карточек/баннеров/таблиц/цитат/кода, `prefers-reduced-motion: reduce`, `[hidden]`, отсутствие внешних URL / `data:image/` / `@import` / `var(--warn)`, а также сохранение всех существующих CSS-тестов.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

- **Pass 1** (Blind Hunter + Edge Case Hunter): `intent_gap=0, bad_spec=0, patch=6, defer=0, reject=0`
  1. `[patched]` Focus-visible cascade overwrite (High/a11y): перемещен единый блок `:focus-visible` после компонентных правил с явными селекторами `.tg-btn.secondary:focus-visible`, `.tg-btn.danger:focus-visible`, `.tg-chip.active:focus-visible`, `.tg-tab.active:focus-visible`.
  2. `[patched]` Forced Colors / High Contrast focus (Medium/a11y): `outline: none;` заменено на `outline: 2px solid transparent; outline-offset: 2px;` в правилах `:focus-visible` и фокусе инпутов.
  3. `[patched]` `.tg-nav-more-menu` vs `.tg-popover` (Medium): повышен селектор до `.tg-popover.tg-nav-more-menu` для сохранения `--surface-elevated` и `--inset-highlight`.
  4. `[patched]` `[hidden]` без `!important` (Medium): обновлено до `[hidden] { display: none !important; }` с сохранением `@media print { .tg-doc-panel[hidden] { display: block !important; } }`.
  5. `[patched]` `dialog.tg-cmdk` и `prefers-reduced-motion: reduce` (Low): блок `@media (prefers-reduced-motion: reduce)` перенесен после `dialog.tg-cmdk` (перед `@media print`) с отключением `transition` и `transform` для `dialog.tg-cmdk` и кнопок.
  6. `[patched]` `var(--text-muted)` в `.tg-maint-meta` (Low): заменено на валидный токен `var(--muted)`.

## Verification Strategy

- Автоматизированные тесты в `internal/api/editorial_ui_test.go`:
  - новый тест `TestWebStyleEditorialPolishCSSContracts` для всех сценариев дельта-спецификации `specs/action-pages/spec.md`;
  - регрессионный прогон существующих UI-тестов (`TestTopNavSingleRowDesktopAndResponsiveLayout`, `TestWebDesignVerticalRhythmAndGridCalibration`, `TestEditorialUINavCountersACLAndCSP`, `TestDocTabsSingleRowAndTopNavOverflowGuard`);
  - полный прогон `go test -race ./internal/api/...` и `go test -race ./...`.

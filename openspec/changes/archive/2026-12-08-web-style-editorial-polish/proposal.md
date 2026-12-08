# Proposal: web-style-editorial-polish

## Why

Текущий Go SSR веб-UI уже имеет единую горизонтальную сетку 1240px, 4px/8px вертикальный ритм и чистую структуру компонентов, однако визуальная полировка на уровне поверхностей, интерактивных элементов и чтения Markdown все еще выглядит плосковато:
- в темной теме не хватает выраженной иерархии поверхностей между фоном, карточками и поднятыми элементами, а резкий стандартный focus outline на кнопках и полях ввода контрастирует со спокойной редакционной эстетикой;
- кнопки (`.tg-btn`), поля ввода (`.tg-input`, `.tg-select`, `.tg-comment`) и сегментные табы (`.tg-tabs` / `.tg-tab`) лишены тонких тактильных акцентов (верхнего 1px блика, мягкого фокус-кольца `--ring`, сдержанного `:active` отклика);
- карточки (`.tg-mail-item`, `.tg-agent-card`, `.tg-doc-card`, `.tg-aside-card`) и баннеры (`.tg-banner`) нуждаются в более четкой визуальной глубине, спокойной иерархии заголовка/метаданных/футера и единой левой акцентной полосе для баннеров и приоритетных состояний;
- таблицы, цитаты и блоки кода внутри `.tg-body` выигрывают от мягкого row-hover без "решетки", более читаемых цитат и аккуратной шапки `.tg-codeblock`.

При этом изменение должно оставаться строго в рамках pure-CSS (`internal/api/templates/styles.css` + автоматизированные тесты в `internal/api/editorial_ui_test.go`), чтобы не ломать HTML-структуру, не нарушать CSP/no-external-assets и не создавать конфликтов с параллельными изменениями шаблонов (`simplify-web-ui`).

## What Changes

- Добавить дельта-требования в `specs/action-pages/spec.md` для визуальной полировки Go SSR веб-UI в стиле спокойного Linear / Notion Editorial на чистом CSS:
  1. **Иерархия поверхностей и мягкая палитра (Light + Dark):** семантические токены `--surface-elevated`, `--ring` (`0 0 0 3px var(--accent-soft)`), `--inset-highlight` и более глубокий теплый контраст темной темы (`--bg`, `--card`, `--surface`, `--surface-hover`, `--border`, `--border-strong`) в `@media (prefers-color-scheme: dark)` и `:root[data-theme="dark"]` с соблюдением WCAG AA.
  2. **Утонченные кнопки, инпуты, селекты и сегментные табы:** тонкий верхний блик и сдержанный `:active` (`transform: translateY(0.5px)` с отключением при `prefers-reduced-motion: reduce`) для `.tg-btn`, мягкий focus-ring `--ring` и спокойная рамка для `.tg-input`, `.tg-select`, `.tg-comment`, утопленный трек и приподнятая активная вкладка для `.tg-tabs` / `.tg-tab.active`.
  3. **Карточки, баннеры и боковая панель:** единая тактильная глубина для `.tg-mail-item`, `.tg-agent-card`, `.tg-doc-card`, `.tg-aside-card`, сдержанные полосы приоритета (`gate-l3`, `is-waiting`, `is-conflict`), улучшенное отделение заголовка/метаданных/футера и левая акцентная полоса в `.tg-banner` (`ok`, `neutral`, `warn`, `error`/`danger`).
  4. **Читаемость Markdown (`.tg-body`), таблиц, цитат и блоков кода:** таблицы в `.tg-table-wrap` с тонкой шапкой, мягким row-hover и горизонтальными разделителями без вертикальной сетки; цитаты `blockquote` с мягкой акцентной левой полосой и подложкой `--surface`; блоки кода `.tg-codeblock` с аккуратной шапкой `--code-head` и утонченной `.tg-copy-btn`.
  5. **Микро-интеракции, доступность и сохранение существующих CSS-контрактов:** единое `:focus-visible` кольцо, отключение `transform`-переходов при `prefers-reduced-motion: reduce`, сохранение всех существующих CSS-инвариантов (`TestTopNavSingleRowDesktopAndResponsiveLayout`, `TestWebDesignVerticalRhythmAndGridCalibration`, отсутствие внешних URL / `data:image/` / `@import`, отсутствие `var(--warn)`, сохранение `[hidden] { display: none; }`).

## Boundaries & Constraints

- **Always:**
  - Изменять только `internal/api/templates/styles.css` и тесты в `internal/api/editorial_ui_test.go`.
  - Сохранять 100% совместимость с существующими CSS-контрактами (сетка 1240px, шкала `--space-*`, высоты тулбара `36px`/`28px`, `.tg-mail-item:hover` без `--shadow-md`, ровно одно правило `.tg-agent-actions`, адаптивный `.tg-topnav`, правила `[hidden]`).
  - Гарантировать отсутствие внешних URL (`http://`, `https://`), `data:image/`, `@import` и неопределенного `var(--warn)` в `styles.css`.
  - Поддерживать три режима темы (`light`, `dark`, системная `prefers-color-scheme: dark`) и `@media (prefers-reduced-motion: reduce)`.
- **Ask First:**
  - Любые изменения Go HTML-шаблонов, обработчиков или JS (`ui_enhance.js`) требуют отдельного согласования.
- **Never:**
  - Не менять HTML-разметку, маршруты, CSP-заголовки или Go-шаблоны в этом изменении.
  - Не добавлять внешние шрифты, иконки, CDN-ресурсы или Node.js/CSS-препроцессоры.
  - Не использовать агрессивные hover-прыжки (`translateY`) или тяжелые тени (`--shadow-md`) на карточках списков.

## Non-Goals

- Изменение HTML-структуры страниц, текстов интерфейса, маршрутизации или серверной логики Go SSR.
- Изменение `internal/api/templates/ui_enhance.js` или поведения HTMX / SSE.
- Переработка раскладки `.tg-topnav`, сетки `.tg-split` или шкалы отступов `--space-1`..`--space-8`.

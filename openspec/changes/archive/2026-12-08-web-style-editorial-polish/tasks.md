# Tasks: web-style-editorial-polish

## Phase 1: CSS-токены и базовые контролы (`styles.css`)

- [x] **1.1 Обновить палитру поверхностей, токены фокуса и темную тему**
  - Добавить `--surface-elevated`, `--ring` и `--inset-highlight` в `:root`, `@media (prefers-color-scheme: dark)` (`:root:not([data-theme="light"])`) и `:root[data-theme="dark"]`.
  - Уточнить темную палитру (`--bg`, `--card`, `--surface`, `--surface-hover`, `--border`, `--border-strong`) для глубокого теплого контраста без "черных дыр" с сохранением WCAG AA.
  - Проверить наличие `[hidden] { display: none; }` и отсутствие `var(--warn)`, внешних URL, `data:image/` и `@import`.
- [x] **1.2 Отполировать кнопки, инпуты, селекты и сегментные табы**
  - Обновить `.tg-btn` (primary/secondary/danger): тонкий верхний блик, `:active` (`transform: translateY(0.5px)`), мягкий hover и `:focus-visible` через `--ring`.
  - Обновить `.tg-input`, `.tg-select`, `.tg-comment`: чистая поверхность `--card`, спокойный border, фокус через `--accent-border` и `--ring`.
  - Обновить `.tg-tabs` / `.tg-tab` / `.tg-tab.active` (утопленный трек, приподнятая активная вкладка, мягкий hover неактивных вкладок) без нарушения контрактных высот `36px`/`28px`.

## Phase 2: Карточки, баннеры, Markdown и доступность (`styles.css`)

- [x] **2.1 Отполировать карточки, боковую панель и баннеры**
  - Привести `.tg-mail-item`, `.tg-agent-card`, `.tg-doc-card`, `.tg-aside-card` к единой тактильной глубине с сохранением спокойного `.tg-mail-item:hover` (без `--shadow-md`) и ровно одного правила `.tg-agent-actions`.
  - Уточнить полосы приоритета (`gate-l3`, `is-waiting`, `is-conflict`) и визуальное отделение заголовка, метаданных и футера карточек.
  - Добавить аккуратную левую акцентную полосу и сбалансированный контраст для `.tg-banner` (ok/default, `neutral`, `warn`, `error`/`danger`).
- [x] **2.2 Улучшить читаемость таблиц, цитат, блоков кода и микро-интеракций**
  - Обновить `.tg-table-wrap` / `.tg-body table` (тонкая шапка `--surface`, мягкий row-hover, четкие горизонтальные линии без вертикальной сетки).
  - Обновить `.tg-body blockquote` и `.tg-codeblock` / `.tg-codehead` / `.tg-copy-btn`.
  - Унифицировать `:focus-visible` и добавить отключение `transform`-переходов и `:active` смещения в `@media (prefers-reduced-motion: reduce)`.

## Phase 3: Автоматизированные тесты и верификация

- [x] **3.1 Добавить автотесты CSS-контрактов в `internal/api/editorial_ui_test.go`**
  - Написать `TestWebStyleEditorialPolishCSSContracts`, покрывающий все OpenSpec-сценарии (токены light/dark, контролы, карточки/баннеры, Markdown, `:focus-visible`, `prefers-reduced-motion`, `[hidden]`, запрет внешних URL и `var(--warn)`).
- [x] **3.2 Проверить отсутствие регрессий**
  - Выполнить `go test -race ./internal/api/...` и убедиться, что проходят все существующие UI-тесты (`TestTopNavSingleRowDesktopAndResponsiveLayout`, `TestWebDesignVerticalRhythmAndGridCalibration`, `TestEditorialUINavCountersACLAndCSP`, `TestDocTabsSingleRowAndTopNavOverflowGuard`).

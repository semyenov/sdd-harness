# Design: fix-topnav-single-row-layout

## Architecture

Верхняя навигация рендерится на сервере функцией `hubTopNavHTML` в `internal/api/page_templates.go` и стилизуется встроенной таблицей стилей `internal/api/templates/styles.css` (подключаемой через версионированный маршрут `/assets/styles.<hash>.css`).

### Причина проблемы

1. Контейнер `.tg-topnav` ограничен `max-width: 1080px` и использует `flex-wrap: wrap`.
2. После добавления 7-го пункта `Агенты` (`#tg-nav-agents`, со статус-точкой `::before` и бейджем `::after`), суммарная ширина бренда `SDD Harness`, 7 ссылок (с 3 потенциальными живыми бейджами), кнопки `Переход Ctrl+K` и имени профиля превышает доступную ширину внутри `1080px`.
3. Из-за `flex-wrap: wrap` блок `.tg-topnav-right` переносится на вторую строку даже на широких десктопных мониторах (`1200-1440px`).

### Целевая верстка (Pure CSS + минимальный HTML)

1. **Десктоп (`>= 960px`, базовые правила `.tg-topnav`):**
   - `.tg-topnav`: `max-width: 1240px; padding: 10px 20px; display: flex; flex-wrap: nowrap; align-items: center; justify-content: space-between; gap: 12px;`.
   - `.tg-topnav-left`: `display: flex; flex-wrap: nowrap; align-items: center; gap: 14px; min-width: 0; flex: 1 1 auto;`.
   - `.tg-topnav .tg-brand`: `flex-shrink: 0; white-space: nowrap;` чтобы бренд `SDD Harness` никогда не переносился на две строки.
   - `.tg-topnav-links`: `display: flex; flex-wrap: nowrap; align-items: center; gap: 2px; min-width: 0; overflow-x: auto; scrollbar-width: none;` (на широких экранах все 7 пунктов помещаются целиком без скролла; `overflow-x: auto` служит предохранителем от переполнения на пограничной ширине без выталкивания `.tg-topnav-right`).
   - `.tg-topnav a`: `padding: 5px 8px; gap: 5px; white-space: nowrap; flex-shrink: 0; font-size: 13px;`.
   - `.tg-topnav-right`: `display: flex; align-items: center; gap: 6px; flex-shrink: 0;`.
   - `.tg-nav-action`: `white-space: nowrap; padding: 4px 9px; gap: 5px; font-size: 12.5px;`.
   - `.tg-cmdk-trigger`: компактная кнопка палитры команд, сохраняющая `data-open-cmdk` и `aria-label="Быстрый переход"`.
   - `.tg-prefs-btn` и `.tg-prefs-label`: кнопка профиля сохраняет `popovertarget="tg-prefs-popover"`, `aria-label="Меню темы и профиля"` и получает `title="<actorLabel>"`; внутренний `<span class="tg-prefs-label">` ограничивает ширину (`max-width: 132px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; display: inline-block;`).

2. **Средние десктопные ширины (`@media (min-width: 960px) and (max-width: 1160px)`):**
   - Скрывается текстовая метка `.tg-cmdk-trigger .tg-cmdk-label { display: none; }`, оставляя компактный бейдж `<span class="tg-kbd">Ctrl+K</span>` и `aria-label="Быстрый переход"`.
   - Дополнительно слегка уплотняются отступы (`.tg-topnav { padding: 10px 14px; gap: 8px; }`, `.tg-topnav-left { gap: 10px; }`, `.tg-topnav a { padding: 5px 6px; }`, `.tg-prefs-label { max-width: 104px; }`), чтобы все 7 пунктов с активными бейджами, бренд и правые кнопки гарантированно помещались в одну строку вплоть до `960px`.

3. **Узкие экраны (`@media (max-width: 959px)`):**
   - Включается чистая двухрядная адаптивная раскладка без наезжания элементов:
     - `.tg-topnav { flex-wrap: wrap; gap: 8px 12px; }`
     - `.tg-topnav-left { display: contents; }`
     - `.tg-topnav .tg-brand { order: 1; }`
     - `.tg-topnav-right { order: 2; }`
     - `.tg-topnav-links { order: 3; flex: 1 0 100%; flex-wrap: nowrap; overflow-x: auto; scrollbar-width: none; -webkit-overflow-scrolling: touch; gap: 4px; padding-bottom: 2px; }`
     - `.tg-topnav-links::-webkit-scrollbar { display: none; }`
   - Текстовая метка `.tg-cmdk-label` на `< 960px` остается видимой, чтобы на мобильном (`<= 640px`), где скрыт `.tg-kbd`, кнопка показывала слово `Переход`.

4. **Мобильные экраны (`@media (max-width: 640px)`):**
   - Сохраняется существующий компактный режим: `.tg-topnav { padding: 8px 12px; gap: 6px 10px; }`, `.tg-topnav-right .tg-kbd { display: none; }`, `.tg-nav-action { padding: 4px 8px; font-size: 12px; }`, `.tg-prefs-label { max-width: 110px; }` и горизонтальная прокрутка `.tg-topnav-links`.

### Инварианты и границы отказов

- Никаких inline `style="..."` атрибутов в HTML (строго классы из `styles.css`).
- Никаких внешних ресурсов, `http://`/`https://`, `data:image/`, `@import`.
- Существующие селекторы `ui_enhance.js` (`[data-open-cmdk]`, `#tg-prefs-popover`, `#tg-nav-inbox`, `#tg-nav-agents`, `#tg-nav-proposals`) и `hx-boost="true"` на `.tg-topnav-links` остаются неизменными.
- Откат тривиален: возврат правил `.tg-topnav*` в `styles.css` и двух кнопок в `hubTopNavHTML` без миграций БД или API.

## Code Map

- `internal/api/page_templates.go` -- функция `hubTopNavHTML`: добавление классов `.tg-cmdk-trigger`, `.tg-cmdk-label`, `.tg-prefs-btn`, `.tg-prefs-label` и атрибута `title` с HTML-экранированным именем пользователя на кнопку профиля.
- `internal/api/templates/styles.css` -- обновление правил `.tg-topnav`, `.tg-topnav-left`, `.tg-topnav .tg-brand`, `.tg-topnav-links`, `.tg-topnav a`, `.tg-topnav-right`, `.tg-nav-action`, добавление правил `.tg-cmdk-trigger`, `.tg-cmdk-label`, `.tg-prefs-btn`, `.tg-prefs-label`, медиа-запросов `@media (min-width: 960px) and (max-width: 1160px)`, `@media (max-width: 959px)` и сохранение `@media (max-width: 640px)`.
- `internal/api/editorial_ui_test.go` -- добавление автотестов проверки CSS-правил однострочной раскладки, компактного диапазона `960-1160px`, адаптивного диапазона `< 960px` / `<= 640px`, HTML-классов, экранирования `title` в `.tg-prefs-btn` и отсутствия inline `style="..."`.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

- **Pass 1** (`intent_gap=0, bad_spec=0, patch=4, defer=0, reject=0`):
  1. `patch` (`internal/api/page_templates.go`): добавлено экранированное полное имя пользователя в `aria-label` кнопки `.tg-prefs-btn` (`aria-label="Меню темы и профиля: <escapedActorLabel>"`).
  2. `patch` (`internal/api/templates/styles.css`): добавлены `padding-block: 4px; margin-block: -4px;` на `.tg-topnav-links` для защиты `:focus-visible` outline от обрезки при `overflow-x: auto`, а в `@media (min-width: 960px) and (max-width: 1160px)` уплотнены `.tg-topnav a` (`padding: 5px 5px; font-size: 12.5px;`) и `.tg-prefs-label` (`max-width: 88px;`).
  3. `patch` (`internal/api/editorial_ui_test.go`): `TestTopNavSingleRowDesktopAndResponsiveLayout` усилен проверкой CSS-правил внутри целевых селекторных/медиа-блоков и проверкой `aria-label` на `.tg-prefs-btn`.
  4. `patch` (`design.md`): зафиксирован Pass 1 в `Review Triage Log`.

## Verification Strategy

- Автоматизированные Go-тесты в `internal/api/editorial_ui_test.go`, проверяющие каждый OpenSpec `Scenario:` из `specs/action-pages/spec.md`:
  - `go test -race ./internal/api/... -run 'TestEditorialUI|TestUnifiedHub|TestTopNav'`
  - `go test -race ./...`
  - `go vet ./...`
  - `ctx agent spec validate --dir . --change fix-topnav-single-row-layout`

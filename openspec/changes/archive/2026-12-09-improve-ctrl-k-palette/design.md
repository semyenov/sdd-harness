# Design: Улучшение палитры команд Ctrl+K

## Architecture

Изменения локализованы в трех файлах клиентского слоя Web UI:
1. **CSS (`internal/api/templates/styles.css`):**
   - `dialog.tg-cmdk`: ширина `min(620px, calc(100vw - 32px))`.
   - `.tg-cmdk-list`: `max-height: min(420px, 60vh)`.
   - `.tg-cmdk-item`: `min-width: 0; overflow: hidden;` и акцентный индикатор для `.tg-cmdk-item.is-active` (`box-shadow: inset 2px 0 0 var(--accent)`).
   - `.tg-cmdk-main`: `flex: 1 1 auto; min-width: 0; display: flex; flex-direction: column; gap: 2px;`.
   - `.tg-cmdk-title`: `white-space: nowrap; overflow: hidden; text-overflow: ellipsis;`.
   - `.tg-cmdk-subtitle`: `font-size: 12px; color: var(--muted); white-space: nowrap; overflow: hidden; text-overflow: ellipsis;`.
   - `.tg-cmdk-meta`: `flex-shrink: 0; max-width: 40%; white-space: nowrap; overflow: hidden; text-overflow: ellipsis;`.
   - `.tg-cmdk-mark`: подсветка совпадений (`background: color-mix(in srgb, var(--accent) 22%, transparent); color: inherit; border-radius: 3px; padding: 0 1px;`).
2. **JS (`internal/api/templates/ui_enhance.js`):**
   - В `renderCmdk`: для `next-inbox` длинное название следующего запроса передается в `subtitle`, а в `meta` остается короткий бейдж `/inbox` (или тип).
   - В `appendCmdkGroup`: рендер `.tg-cmdk-main` (`.tg-cmdk-title` + опциональный `.tg-cmdk-subtitle`) и `.tg-cmdk-meta`, безопасная подсветка совпадений `appendHighlightedText(parent, text, query)`, синхронизация `is-active` по `mouseenter`.
   - При открытии палитры: `cmdkList.scrollTop = 0`.
   - В обработчике `keydown` на `#tg-cmdk-input`: поддержка `Ctrl+N`/`Ctrl+P` наряду с `ArrowDown`/`ArrowUp`.
3. **Шаблон (`internal/api/views/layout.templ` + `layout_templ.go`):**
   - Обновить `.tg-cmdk-foot` на компактные релевантные подсказки палитры (`↑/↓ выбор`, `Enter открыть`, `Esc закрыть`, `g i/t/a/p/s/e/m разделы`).

## Code Map

- `internal/api/templates/styles.css` -- обновить стили `dialog.tg-cmdk`, `.tg-cmdk-item`, `.tg-cmdk-main`, `.tg-cmdk-title`, `.tg-cmdk-subtitle`, `.tg-cmdk-meta`, `.tg-cmdk-mark`, `.tg-cmdk-foot`.
- `internal/api/templates/ui_enhance.js` -- обновить `appendCmdkGroup`, `renderCmdk`, открытие палитры и клавиатурную навигацию.
- `internal/api/views/layout.templ` и `internal/api/views/layout_templ.go` -- обновить подвал `.tg-cmdk-foot` и перегенерировать `templ`.
- `internal/api/web_ui_visual_audit_test.go` (или новый тест в `internal/api/`) -- проверить наличие новых классов, безопасного рендера и обновленного подвала.

## Spec Change Log

<!-- Append-only log of spec clarifications during implementation -->

## Review Triage Log

<!-- Append-only log of adversarial review findings and triage decisions -->

## Verification Strategy

- `go test ./internal/api/...` -- проверка Web UI шаблонов, ассетов и визуального аудита.
- `ctx agent check --dir <wt>` и `ctx agent arch check --dir <wt>`.

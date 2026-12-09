# Design: fix-nav-more-popover-position

## Architecture

1. **CSS Anchor Positioning (прогрессивное улучшение в `styles.css`):**
   - `.tg-nav-more-btn` получает `anchor-name: --tg-nav-more;`.
   - В `@supports (anchor-name: --tg-nav-more)` для `.tg-popover.tg-nav-more-menu` задается `position-anchor: --tg-nav-more; top: calc(anchor(bottom) + 6px); left: anchor(left); right: auto;`.
2. **JS-позиционирование (универсально для всех браузеров в `ui_enhance.js`):**
   - Функция `positionNavMore()` читает `btn.getBoundingClientRect()` у `#tg-nav-more-btn`, вычисляет `left = clamp(rect.left, 12, window.innerWidth - width - 12)` и `top = rect.bottom + 6`, и применяет `left`, `top`, `right: "auto"` на `#tg-more-popover`.
   - Вызывается на `beforetoggle` (когда `ev.newState === "open"`), `toggle` (при открытии) и на `resize` (если поповер открыт). При закрытии сбрасывать не нужно, при следующем открытии координаты пересчитываются.

## Code Map

- `internal/api/templates/styles.css` -- CSS anchor-привязка `.tg-nav-more-btn` и `.tg-popover.tg-nav-more-menu`.
- `internal/api/templates/ui_enhance.js` -- функция `positionNavMore()` и обработчики `beforetoggle`/`resize`.
- `internal/api/simplify_web_ui_test.go` -- тест контракта позиционирования `#tg-more-popover`.

## Spec Change Log

<!-- Append-only -->

## Review Triage Log

<!-- Append-only -->

## Verification Strategy

- `go vet ./...`
- `go test -race -count=1 ./internal/api/...`
- `ctx agent spec validate --dir <wt> --change fix-nav-more-popover-position`

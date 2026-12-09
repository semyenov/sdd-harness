# Design: Улучшение хедера TopNav и палитры команд Cmd+K (`polish-topnav-and-cmdk`)

## Architecture

Все изменения выполняются в `internal/api/templates/styles.css` и `internal/api/templates/ui_enhance.js` с сохранением полной совместимости с существующей разметкой `TopNav` и `#tg-cmdk`:
1. **TopNav (`styles.css`):**
   - `.tg-topnav .tg-brand`: разделитель справа (`padding-right: 14px; border-right: 1px solid var(--border);` или `::after`).
   - `.tg-topnav-links a.active`: мягкая заливка `var(--surface)` без грубой рамки.
   - `.tg-nav-more-btn` и `.tg-prefs-btn`: легкий ghost-стиль (`border-color: transparent; background: transparent;`, легкий hover `var(--surface)`), чтобы визуально не спорить с активным табом и поиском.
   - Бейдж счетчика у `.tg-nav-more-btn[data-count]::after` (справа, а не `::before` слева).
2. **macOS `⌘K` (`ui_enhance.js`):**
   - При инициализации на macOS обновлять текст `.tg-cmdk-trigger .tg-kbd` на `⌘K`.
3. **Палитра команд `#tg-cmdk` (`styles.css`):**
   - `.tg-cmdk { width: min(640px, calc(100vw - 24px)); }`
   - `.tg-cmdk-item`: `width: 100%; box-sizing: border-box;` + `.tg-cmdk-meta { flex-shrink: 0; max-width: 45%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }`
   - `.tg-cmdk-item.is-active`: `background: var(--accent-soft); box-shadow: none;` (без изогнутой левой полоски).

## Code Map

- `internal/api/templates/styles.css` -- стили `TopNav` и `#tg-cmdk`.
- `internal/api/templates/ui_enhance.js` -- подстановка `⌘K` на macOS.
- `internal/api/topnav_cmdk_polish_test.go` -- регрессионные тесты для хедера и `Cmd+K`.

## Spec Change Log

<!-- Append-only -->

## Review Triage Log

- 2026-12-09 (pass 1, self-review): `intent_gap=0`, `bad_spec=0`, `patch=0`, `defer=0`, `reject=0`. Стили TopNav, `#tg-cmdk` и `⌘K` на macOS проверены.

## Verification Strategy

- `go vet ./...`
- `go test -race ./internal/api/...`
- `ctx agent spec validate --dir . --change polish-topnav-and-cmdk`
- `ctx agent arch check --dir .`

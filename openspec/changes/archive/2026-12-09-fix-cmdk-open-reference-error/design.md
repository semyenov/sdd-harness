# Design: Исправление Ctrl+K и мобильного оглавления (`fix-cmdk-open-reference-error`)

## Architecture

1. `internal/api/templates/ui_enhance.js:631`:
   - `const { cmdk, cmdkInput, cmdkList } = getCmdkEls();`
2. `internal/api/templates/styles.css:3039`:
   - Удалить `display: grid;` (и лишний `padding: 8px 0 0; margin: 0;` для `details.tg-toc-mobile`, т.к. это были стили для `ul.tg-toc-mobile-list`, ошибочно примененные к `.tg-toc-mobile`) и явно зафиксировать `details.tg-toc-mobile { display: none; }` на десктопе.

## Code Map

- `internal/api/templates/ui_enhance.js` -- деструктуризация `cmdkList` в `openCmdk()`.
- `internal/api/templates/styles.css` -- скрытие `details.tg-toc-mobile` на десктопе.
- `internal/api/cmdk_open_test.go` -- регрессионный тест для `openCmdk()` и `details.tg-toc-mobile`.

## Spec Change Log

<!-- Append-only -->

## Review Triage Log

- 2026-12-09 (pass 1, self-review): `intent_gap=0`, `bad_spec=0`, `patch=0`, `defer=0`, `reject=0`. Точечный фикс `openCmdk()` и `.tg-toc-mobile` проверен.

## Verification Strategy

- `go test -race ./internal/api/...`
- `ctx agent spec validate --dir . --change fix-cmdk-open-reference-error`
- `ctx agent arch check --dir .`

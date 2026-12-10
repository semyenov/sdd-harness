# Design: Top Document Filter Bar on Action Pages (/pages/{id})

## Architecture

- **`internal/api/views/action_page.templ`**:
  - Above `<div class="ctx-body ...">` when `len(data.DocSections) > 0`, render a compact pill/tab bar with `data-doc-tabs` and `data-doc-tab={ sec.ID }` for each section plus `data-doc-tab="all"` (`Все`).
- **`internal/api/templates/ui/60_doc_ui.js`**:
  - Update `activateDocTab` to query all `[data-doc-tabs] [data-doc-tab]` buttons within the page container (instead of only the single `tabsEl`) so clicking either the top bar or the right-rail nav highlights the active document in both places.

## Code Map

- `internal/api/views/action_page.templ` (+ generated `action_page_templ.go`)
- `internal/api/templates/ui/60_doc_ui.js` (+ rebuilt `input.js` / `input.min.js` if bundled via Makefile)

## Verification Strategy

- Run `templ generate -path internal/api/views`.
- Run `go vet ./...` and `go test -race ./internal/api/...`.
- Run `ctx agent arch check --dir .` and `ctx agent spec validate`.

## Spec Change Log

## Review Triage Log

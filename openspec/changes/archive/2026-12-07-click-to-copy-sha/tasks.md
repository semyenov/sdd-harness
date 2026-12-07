# Tasks: click-to-copy-sha

## Phase 1: Implementation

- [x] **1.1 Add dashed `.tg-copyable` style and `.is-copied` feedback (`internal/api/templates/styles.css`, `internal/api/templates/ui_enhance.js`)**
  - Add `.tg-copyable` dashed border styling and toggle `.is-copied` in `copyText`.
- [x] **1.2 Replace standalone SHA copy buttons with clickable `.tg-copyable` tokens and load spec material excerpts (`internal/api/page_templates.go`, `inbox_page.go`, `decision_actions.go`, `templates/{spec_detail,action_page,review_page,specs,proposals}.html`)**
  - Remove `"Копировать"` / `"Копировать SHA"` buttons next to SHA values, expose full SHA on `/specs` and `/proposals` cards, and render clickable `.tg-copyable` buttons with `data-copy-text`.
  - In `handleGetSpecsHTML`, fall back to `deps.Repo.GetMaterial(ctx, s.SourceMaterialID)` (checking `ExposureActive` and `confirmed`/`team`) when `s.BodyText == ""` so `/specs` cards render real excerpts and requirement/scenario counts on PostgreSQL.
- [x] **1.3 Add tests and verify (`internal/api/editorial_ui_test.go`)**
  - Verify `.tg-copyable` tokens with full SHA, absence of standalone SHA copy buttons, preserved `data-copy-code`, `/specs` excerpt/count resolution from `SourceMaterialID` when `SpecRecord.BodyText` is empty, and run `ctx agent check` + `go test -race ./...`.

# Tasks: Templ Migration Wave 2

- [x] 1. Create OpenSpec change `openspec/changes/templ-migration-wave2/` (`proposal.md`, `design.md`, `tasks.md`, `specs/templ-migration/spec.md`)
- [x] 2. Implement `internal/api/views/proposal_detail.templ` and update `internal/api/decision_actions.go`
- [x] 3. Implement `internal/api/views/spec_detail.templ` and update `internal/api/specs_page.go`
- [x] 4. Implement `internal/api/views/architecture.templ` and update `internal/api/architecture_page.go`
- [x] 5. Remove legacy `.html` templates, remove `...PageTmpl` from `internal/api/page_templates.go`, and update `internal/api/unify_web_ui_test.go`
- [x] 6. Run `templ generate -path internal/api/views`, `go test -race ./internal/api/...`, `go run ./cmd/ctx agent spec validate`, and `go run ./cmd/ctx agent arch check --dir .`

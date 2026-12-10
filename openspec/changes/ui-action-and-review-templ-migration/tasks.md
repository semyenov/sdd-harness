# Tasks: ui-action-and-review-templ-migration

- [ ] 1. Create `internal/api/views/action_page.templ` with `ActionPageData` and `ActionPage` component wrapped in `BaseLayout` and reusing `views/ui/*` primitives; generate `internal/api/views/action_page_templ.go` via `templ generate`.
- [ ] 2. Switch `internal/api/action_pages_ssr.go` (`handleGetActionPageHTML`) and `internal/api/action_pages_respond.go` (error re-renders) from `actionPageTmpl.Execute` to `renderTempl(..., views.ActionPage(...))`.
- [ ] 3. Create `internal/api/views/review_page.templ` with `ReviewPageData` and `ReviewPage` component wrapped in `BaseLayout`, reusing `views/ui/*` primitives and passing WebCrypto signing parameters safely via `data-*` attributes; generate `internal/api/views/review_page_templ.go` via `templ generate`.
- [ ] 4. Switch all `reviewPageTmpl.Execute` call sites in `internal/api/review_page.go` to `renderTempl(..., views.ReviewPage(...))`.
- [ ] 5. Delete legacy HTML templates (`internal/api/templates/action_page.html`, `review_page.html`, `inbox.html`, `thread.html`) and remove `html/template` parsing, `baseTemplateFuncs`, `*PageTmpl` variables, and unused bridge helpers from `internal/api/page_templates.go`.
- [ ] 6. Add/update unit and integration tests covering all `Scenario:` cases (including positive and negative cases for `/pages/{id}`, `/reviews/{id}`, and absence of `*.html` templates in `internal/api/templates/`).
- [ ] 7. Run `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) and `ctx agent arch check --dir .`.

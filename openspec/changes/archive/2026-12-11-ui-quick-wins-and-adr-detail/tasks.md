# Tasks: Web UI Quick Wins and ADR Detail Editorial Layout

- [x] 1. Add list search SSR coverage in `internal/api/editorial_ui_test.go`, then make the HTMX search fields visible in `internal/api/views/{inbox,tasks,proposals,specs,events}.templ`.
- [x] 2. Extend dock SSR assertions in `internal/api/editorial_ui_test.go`, then style and position the sticky dock in `internal/api/views/{action_page,review_page}.templ`.
- [x] 3. Add success and error route assertions in `internal/api/adrs_test.go`, then wire Editorial Markdown, linked TOC, Passport, and shared error pages in `internal/api/ui_adrs.go` and `internal/api/views/adrs.templ`.
- [x] 4. Regenerate `internal/api/views/*_templ.go` and `internal/api/templates/styles.css` with `make templ css`. Run the targeted SSR tests, `make check`, and `ctx agent arch check --dir .`, then check the dock on both long pages at desktop and narrow widths.

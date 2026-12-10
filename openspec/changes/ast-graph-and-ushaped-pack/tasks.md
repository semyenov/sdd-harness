# Tasks: Go AST Symbol Graph and U-Shaped Context Pack

- [x] Create OpenSpec change `openspec/changes/ast-graph-and-ushaped-pack/` (`proposal.md`, `design.md`, `tasks.md`, `specs/context-pack/spec.md`)
- [x] Implement pure-Go `go/ast` exported symbol graph extractor in `internal/openspec/discover_ast.go` and integrate into `DiscoverRepository` and `FormatDiscoverMarkdown`
- [x] Implement `OrderUShaped` in `internal/contextpack/pack.go` and apply it in `Assemble`
- [x] Add unit tests in `internal/openspec/discover_test.go` and `internal/contextpack/pack_test.go`
- [x] Run `go test -race ./internal/openspec/... ./internal/contextpack/...` and `go run ./cmd/ctx agent arch check --dir .`

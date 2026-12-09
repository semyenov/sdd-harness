# Design: go-modernize-and-gofmt

## Approach

1. Run `go fix ./...` inside the isolated worktree so Go 1.26's built-in modernizers apply safe, semantics-preserving upgrades (`slices`, `maps`, `min`/`max`, range-over-int, `any`, etc.).
2. Run `gofmt -s -w` across all non-generated Go files under `cmd/` and `internal/`.
3. Restore any generated files (`internal/hubclient/client_gen.go`, `internal/store/dbgen/`, `*_templ.go`) if touched by tooling, keeping the diff strictly focused on hand-written Go source.
4. Verify with `gofmt -l`, `go vet ./...`, `go test ./...`, `ctx agent arch check`, and `ctx agent spec validate`.

## Verification Strategy

- `gofmt -l` on non-generated Go files in `cmd/` and `internal/` returns empty output.
- `go vet ./...` exits 0.
- `go test -count=1 ./...` passes across all packages.
- `ctx agent arch check` passes with 0 violations.
- `ctx agent spec validate --change go-modernize-and-gofmt` passes.

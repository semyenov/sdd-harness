# Tasks: go-modernize-and-gofmt

## Phase 1: Modernization and Formatting

- [x] **1.1 Apply Go 1.26 modernizations and gofmt -s across cmd/ and internal/**
  - Run `go fix ./...` and `gofmt -s -w` on hand-written Go files under `cmd/` and `internal/`.
  - Ensure generated files (`client_gen.go`, `dbgen/*`, `*_templ.go`) remain clean and unmodified.

## Phase 2: Verification

- [x] **2.1 Verify formatting, vet, tests, and architecture invariants**
  - Confirm `gofmt -l` reports zero unformatted hand-written Go files in `cmd/` and `internal/`.
  - Run `go vet ./...`, `go test -count=1 ./...`, `ctx agent arch check`, and `ctx agent spec validate`.

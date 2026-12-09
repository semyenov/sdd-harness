# Capability: go-modernize-and-gofmt

## ADDED Requirements

### Requirement: Repository-wide Go 1.26 formatting and safe modernization
All hand-written Go source files under `cmd/` and `internal/` SHALL conform to `gofmt -s` formatting and apply safe, behavior-preserving Go 1.26 `go fix` modernizations without modifying generated artifacts (`client_gen.go`, `dbgen/*`, `*_templ.go`) or changing runtime behavior.

#### Scenario: Hand-written Go files are gofmt-clean and pass full verification
- **GIVEN** `go fix ./...` and `gofmt -s -w` have been applied to hand-written Go files in `cmd/` and `internal/`
- **WHEN** `gofmt -l`, `go vet ./...`, `go test -count=1 ./...`, and `ctx agent arch check` are executed
- **THEN** `gofmt -l` reports zero unformatted hand-written Go files
- **AND** `go vet`, all Go tests, and C3 architecture checks pass with zero regressions

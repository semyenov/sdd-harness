# Design: Устранение замечаний modernize в cmd/ctx и internal/harness

## Architecture

Точечный стилистический рефакторинг под идиомы Go 1.26 без изменения контрактов, C3-границ и поведения runtime.

## Code Map

- `cmd/ctx/apply_test.go` -- `strings.Cut(localText, "  ctx-serve:")`.
- `internal/harness/engine_race_test.go` -- `wg.Go(...)` для 3 конкурентных горутин.
- `internal/harness/policy_shell.go` -- `for i, tok := range tokens` и `slices.ContainsFunc(..., isSensitiveShellToken)`.

## Spec Change Log

## Review Triage Log

## Verification Strategy

- `ctx agent check --dir .` (`go-vet`, `golangci-lint`, `go-test -race`, `arch_fitness`, `arch-c3`).
- `ctx agent spec validate --dir . --change lint-modernize-hardening`.

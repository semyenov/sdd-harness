# Tasks: fix-multiline-snils-regression

## Phase 1: Implementation

- [x] **1.1 Restore whitespace and newline separator in reSNILS**
  - Update `reSNILS` in `internal/security/redact.go` to `\b\d{3}-\d{3}-\d{3}[\s\-]\d{2}\b` so whitespace (including `\n`) and `-` separators before the 2-digit checksum are redacted fail-closed while preserving `\b` boundaries.
- [x] **1.2 Update SNILS unit tests for multiline redaction and overlong boundaries**
  - Update `TestRedactPIIBoundariesAndSNILS` in `internal/security/redact_test.go` to assert `"123-456-789\n01"` is redacted to `"[REDACTED:SNILS]"` (`stats["SNILS"] == 1`) and retain negative checks that `"9123-456-789-01"` and `"123-456-789-012"` remain untouched.
- [x] **1.3 Verify targeted regressions and full check suite**
  - Run `go test -race ./internal/security/... ./internal/api/...` (confirming `TestActionPagesAPI` `multiline-snils` passes), `make check`, `ctx agent spec validate --dir . --change fix-multiline-snils-regression`, and `ctx agent arch check --dir .`.

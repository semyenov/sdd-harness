# Tasks: harden-security-scanner-and-notify

## Phase 1: Security Scanner Hardening (`internal/security`)

- [x] **1.1 Fail-closed uninitialized Scanner and secret regex hardening**
  - Update `internal/security/redact.go` (`DetectSecrets`, `SanitizeForIngestion`):
    - Return `[]SecretFinding{{RuleID: "scanner-uninitialized", Description: "secret scanner detector is not initialized"}}` immediately when `s == nil || s.detector == nil` (before empty-text short-circuit).
    - Extend `reExplicitSecret` to cover Base64 padding (`=`) and common password punctuation.
    - Add `reURLCredentials` (`url-embedded-credentials`) for URLs carrying `<user>:<pass>@` or `:<pass>@` in authority userinfo without false positives on clean URLs or emails.
    - Compute accurate 1-based line numbers (`1 + strings.Count(text[:idx[0]], "\n")`) for all fallback regex findings via `FindAllStringIndex`.
- [x] **1.2 Tighten PII regex boundaries and SNILS separator support**
  - Update `internal/security/redact.go` (`rePhoneRU`, `reINN`, `reOGRN`, `reSNILS`, `RedactPIIWithStats`):
    - Anchor `rePhoneRU` against preceding digits/word chars so 12+ digit numeric IDs/timestamps containing `8` followed by 10 digits are not falsely redacted.
    - Add Unicode-safe word/digit boundaries to `reINN` and `reOGRN` and `\b` boundaries to `reSNILS` so English words like `"beginning"` followed by 10 digits and overlong numbers are not falsely redacted.
    - Update `reSNILS` to match both space (`NNN-NNN-NNN CC`) and hyphen (`NNN-NNN-NNN-CC`) checksum separators.
- [x] **1.3 Add unit tests for scanner and PII hardening**
  - Update `internal/security/redact_test.go` with `TestScannerUninitializedFailClosed`, `TestScannerExplicitSecretsURLCredsAndLines`, and `TestRedactPIIBoundariesAndSNILS` covering all positive and negative OpenSpec scenarios.
  - Verify with `go test -race -v ./internal/security/...`.

## Phase 2: Independent Per-Field Notification Sanitization (`internal/notify`)

- [x] **2.1 Refactor `Dispatcher.Dispatch` for independent per-field sanitization**
  - Update `internal/notify/dispatcher.go`:
    - Scan `ev.EntityID`, `ev.Title`, full untruncated `ev.Summary`, and `ev.WebURL` independently through `d.Scanner.SanitizeForIngestion`.
    - Truncate `safeSummary` to `maxSummaryRunes` only after secret scanning and PII redaction succeed.
    - Remove `\n`-joining, `strings.SplitN(..., "\n", 3)`, and all raw-value fallbacks.
    - Fail closed on `nil` or uninitialized `&security.Scanner{}` or any blocked field: increment `blockedCount`, write `connector.notify` `deny` audit event without raw secrets or unsanitized PII (redacting `EntityID` in audit when `EntityID` is blocked or unscannable), and return `ErrSecretBlocked`.
- [x] **2.2 Add unit tests for notification dispatcher hardening**
  - Update `internal/notify/dispatcher_test.go` with `TestDispatcher_FailClosedPerFieldAndScannerState` (secret past rune 500 in `Summary`, secret in `EntityID` and `WebURL`, `nil` and `&security.Scanner{}` blocking + audit hygiene) and `TestDispatcher_MultilineAndPerFieldPIIRedaction` (multiline `Title`/`Summary` with PII preserving exact `payload.WebURL` and sanitized `EntityID`).
  - Verify with `go test -race -v ./internal/notify/...`.

## Phase 3: Full Verification

- [x] **3.1 Run repository verification gates**
  - Run `go test -race ./internal/security/... ./internal/notify/...`.
  - Run `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`).
  - Run `ctx agent arch check --dir .`.

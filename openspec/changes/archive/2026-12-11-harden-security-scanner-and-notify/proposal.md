---
wave: 1
owned_paths:
  - internal/security/redact.go
  - internal/security/redact_test.go
  - internal/notify/dispatcher.go
  - internal/notify/dispatcher_test.go
---
# Proposal: harden-security-scanner-and-notify

## Why

The shared secret scanner (`internal/security/redact.go`) and outbound notification dispatcher (`internal/notify/dispatcher.go`) have defense-in-depth gaps that violate fail-closed security and deterministic PII redaction guarantees:

1. **Fail-open uninitialized scanner**: `Scanner.DetectSecrets` currently skips `s.detector.DetectString` when `s == nil || s.detector == nil`, allowing a `nil` or zero-value `&Scanner{}` to silently bypass gitleaks detection.
2. **Secret detector blind spots and missing line metadata**: `reExplicitSecret` misses Base64 padding (`=`) and common password punctuation, URL-embedded credentials (e.g., `postgres://<user>:<pass>@host`, `https://<user>:<token>@host`) are not caught by an explicit fallback rule, and fallback regex findings report hardcoded `Line: 0` instead of accurate 1-based line numbers.
3. **PII regex false positives and SNILS gap**: Unanchored `rePhoneRU` falsely redacts 12+ digit numeric IDs/timestamps containing `8` followed by 10 digits (e.g., `<prefix>8<10-digits>`); `reINN`/`reOGRN`/`reSNILS` lack word and digit boundaries so English words like `"beginning"` followed by a 10-digit number or prefixes of longer numbers are falsely redacted; `reSNILS` misses hyphen-separated checksums (`NNN-NNN-NNN-CC`).
4. **Notification sanitization bypass and corruption**: `Dispatcher.Dispatch` truncates `ev.Summary` to 500 runes before scanning (allowing secrets beyond rune 500 to bypass detection), joins fields with `\n` and splits with `strings.SplitN(..., "\n", 3)` (corrupting `payload.WebURL` on multiline summaries/titles), falls back to raw unsanitized values when split counts differ, and skips scanning `ev.EntityID` altogether (allowing raw PII or secrets in `EntityID` to leak outbound and into `audit_events`).

## What Changes

- **Delta `specs/security-and-audit/spec.md`**:
  - Require `Scanner.DetectSecrets` to fail closed on `s == nil || s.detector == nil` by returning synthetic blocking finding `SecretFinding{RuleID: "scanner-uninitialized", Description: "secret scanner detector is not initialized"}` before empty-input checks, ensuring `SanitizeForIngestion` blocks fail-closed whenever invoked on a `nil` or zero-value `&Scanner{}`.
  - Extend explicit secret detection to cover Base64 padding (`=`) and common password punctuation in `reExplicitSecret`, add explicit detection of URL-embedded credentials (`url-embedded-credentials`), and compute accurate 1-based line numbers for all fallback regex findings.
  - Tighten PII regex boundaries for `rePhoneRU`, `reINN`, `reOGRN`, and `reSNILS` (Unicode-safe word/digit boundaries) and support both whitespace and hyphen SNILS checksum separators (`NNN-NNN-NNN CC` and `NNN-NNN-NNN-CC`).
- **Delta `specs/owa-and-achat-connectors/spec.md`**:
  - Require `Dispatcher.Dispatch` to sanitize `ev.Title`, full untruncated `ev.Summary`, `ev.WebURL`, and `ev.EntityID` independently through `d.Scanner.SanitizeForIngestion`, truncating `ev.Summary` to `maxSummaryRunes` only after secret scanning and PII redaction succeed.
  - Remove the `\n`-join / `strings.SplitN(..., "\n", 3)` round-trip and all raw-value fallbacks, ensuring fail-closed blocking on any blocked field or `nil`/uninitialized scanner and preventing raw PII/secret leakage outbound or into `audit_events`.

## Boundaries & Constraints

- **Always:** Preserve pure Go 1.26+ stdlib + existing `gitleaks/v8` dependency only; keep public function signatures (`NewScanner`, `DetectSecrets`, `SanitizeForIngestion`, `RedactPII`, `RedactPIIWithStats`, `Dispatcher.Dispatch`, `ErrSecretBlocked`) backward-compatible; stay strictly within the 4 owned paths; verify with `go test -race`, `make check`, `ctx agent spec validate`, and `ctx agent arch check`.
- **Ask First:** Any breaking change to `Scanner` or `Dispatcher` public Go method signatures, changes to `audit_events` PostgreSQL schema, or modifications outside `owned_paths`.
- **Never:** Bypass SDD phase gates, log raw secrets or unsanitized PII in `audit_events` or error strings, allow `internal/security` or `internal/notify` to import `internal/harness`, or touch host `~/.ctx` / `.worktrees/`.

## Non-Goals

- Changing gitleaks upstream default ruleset configuration or adding external secret-scanning binaries/services.
- Modifying ingestion workers (`internal/jobs`, `internal/sources/*`), HTTP handlers (`internal/api`), or River queue deduplication logic.
- Altering `maxSummaryRunes` (remains 500) or L0-L3 risk-level channel routing semantics.

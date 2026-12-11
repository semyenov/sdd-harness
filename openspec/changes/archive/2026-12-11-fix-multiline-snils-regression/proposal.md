---
wave: 2
owned_paths:
  - internal/security/redact.go
  - internal/security/redact_test.go
---
# Proposal: fix-multiline-snils-regression

## Why

A prior hardening pass restricted the `reSNILS` separator before the 2-digit checksum in `internal/security/redact.go` from `[\s\-]` to `[ \t\-]`. This introduced a fail-closed PII redaction regression where newline-split SNILS obfuscation (`"СНИЛС:\n123-456-789\n00"`) bypasses `security.RedactPIIWithStats`, breaking `TestActionPagesAPI` (`internal/api/action_pages_test.go:115`). Restoring `[\s\-]` closes the obfuscation bypass while keeping word/digit boundaries intact against overlong numeric sequences.

## What Changes

- Modify capability `security-and-audit` (`Requirement: Детерминированное маскирование российских персональных данных (PII)`) so `reSNILS` explicitly requires matching whitespace separators including newlines (`[\s\-]`) as well as hyphens (`-`) while keeping `\b` boundaries on both ends.
- Restore `[\s\-]` in `reSNILS` in `internal/security/redact.go` (`\b\d{3}-\d{3}-\d{3}[\s\-]\d{2}\b`).
- Update `internal/security/redact_test.go` so multiline SNILS (`"123-456-789\n01"`) is verified as redacted (`[REDACTED:SNILS]`, `stats["SNILS"] == 1`) while overlong non-SNILS sequences (`"9123-456-789-01"`, `"123-456-789-012"`) remain untouched.

## Boundaries & Constraints

- **Always:** Keep `internal/security` pure Go with fail-closed secret scanning before PII redaction, preserve all existing PII patterns and false-positive guards (`rePhoneRU`, `reINN`, `reOGRN`, overlong SNILS-like numbers), and restrict production/test edits to owned paths (`internal/security/redact.go`, `internal/security/redact_test.go`).
- **Ask First:** Any change to other PII regexes, secret scanner rules, public Go signatures in `internal/security`, or HTTP behavior in `internal/api`.
- **Never:** Bypass SDD phase gates, weaken `internal/api/action_pages_test.go` (`multiline-snils`), leak raw PII or secrets in logs, or remove `\b` boundaries that prevent matching overlong numeric sequences.

## Non-Goals

- Modifying `internal/api/action_pages_test.go` or action-pages API handlers.
- Modifying other PII patterns (`reAccount20`, `reCard16`, `rePassport`, `reOGRN`, `reINN`, `reEmail`, `rePhoneRU`) or secret detection logic.

# Design: fix-multiline-snils-regression

## Architecture

This change makes a targeted, pure-Go fix inside `internal/security` without altering C3 package dependencies (`openspec/architecture.yaml`) or public function signatures:

1. **Multiline-safe `reSNILS` pattern (`internal/security/redact.go:36`)**:
   - Restore the separator class before the 2-digit checksum from `[ \t\-]` to `[\s\-]`:
     ``reSNILS = regexp.MustCompile(`\b\d{3}-\d{3}-\d{3}[\s\-]\d{2}\b`)``
   - Go RE2 `\s` matches `[\t\n\f\r ]`, so SNILS values split across a newline before the checksum (`123-456-789\n00`, `123-456-789\n01`) are deterministically matched and replaced with `[REDACTED:SNILS]`.
   - This directly restores fail-closed PII blocking in action-pages creation (`internal/api/action_pages_test.go:115`, case `multiline-snils`) and all other callers of `security.RedactPII`, `security.RedactPIIWithStats`, and `Scanner.SanitizeForIngestion`.
   - Word/digit boundaries (`\b`) on both sides remain unchanged, so sequences with an extra leading or trailing digit (`9123-456-789-01`, `123-456-789-012`) continue to be rejected without false positives.

2. **Unit test alignment (`internal/security/redact_test.go`)**:
   - Remove `"123-456-789\n01"` from the negative false-positive subtest in `TestRedactPIIBoundariesAndSNILS` and update the subtest description accordingly.
   - Add an explicit positive assertion verifying that `"123-456-789\n01"` is redacted to `"[REDACTED:SNILS]"` with `stats["SNILS"] == 1`, while keeping negative assertions for `"9123-456-789-01"`, `"123-456-789-012"`, long numeric IDs, English/Russian `inn`/`ogrn` substrings, and overlong INN/OGRN numbers.

## Code Map

- `internal/security/redact.go` -- restore `[\s\-]` separator in `reSNILS` (`\b\d{3}-\d{3}-\d{3}[\s\-]\d{2}\b`) while preserving `\b` anchors on both ends.
- `internal/security/redact_test.go` -- assert multiline SNILS (`"123-456-789\n01"`) is redacted as `"[REDACTED:SNILS]"` with `stats["SNILS"] == 1`, and keep negative boundary checks for overlong SNILS-like sequences (`"9123-456-789-01"`, `"123-456-789-012"`).

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

## Verification Strategy

All tests are hermetic pure-Go tests without host `~/.ctx`, `.worktrees/`, or external network dependencies.

| Scenario | Test |
| --- | --- |
| `security-and-audit`: Текст с российскими PII заменяется на стабильные заглушки | `internal/security/redact_test.go::TestScannerSanitizeForIngestion`, `TestRedactPIIWithStats` |
| `security-and-audit`: СНИЛС маскируется как с пробелом, так и с дефисом перед контрольным числом | `internal/security/redact_test.go::TestRedactPIIBoundariesAndSNILS` |
| `security-and-audit`: Многострочный СНИЛС с переносом строки перед контрольным числом маскируется fail-closed | `internal/security/redact_test.go::TestRedactPIIBoundariesAndSNILS`, `internal/api/action_pages_test.go::TestActionPagesAPI` (`multiline-snils`) |
| `security-and-audit`: Длинные числовые ID, английские слова с подстрокой inn и числа неверной длины не маскируются ложно | `internal/security/redact_test.go::TestRedactPIIBoundariesAndSNILS` |

Verification commands before completion:
- `go test -race ./internal/security/... ./internal/api/...`
- `make check`
- `ctx agent spec validate --dir . --change fix-multiline-snils-regression`
- `ctx agent arch check --dir .`

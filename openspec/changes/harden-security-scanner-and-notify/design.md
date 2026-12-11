# Design: harden-security-scanner-and-notify

## Architecture

This change hardens two pure-Go security boundaries without altering C3 package dependencies (`openspec/architecture.yaml`) or public Go signatures:

1. **Secret Scanner Fail-Closed Invariant (`internal/security/redact.go`)**:
   - `Scanner.DetectSecrets(text string) []SecretFinding` checks `if s == nil || s.detector == nil` as its very first statement (before `strings.TrimSpace(text) == ""`), immediately returning:
     `[]SecretFinding{{RuleID: "scanner-uninitialized", Description: "secret scanner detector is not initialized"}}`.
   - Because `Scanner.SanitizeForIngestion(text string) (string, []SecretFinding)` delegates directly to `s.DetectSecrets(text)` and returns `("", findings)` whenever `len(findings) > 0`, both `(*Scanner)(nil)` and `&Scanner{}` fail closed deterministically across every caller (ingestion, hooks, API, notify) while preserving the existing `(string, []SecretFinding)` return signature.
   - Fallback regex detectors (`pem-private-key`, `bearer-token`, `generic-secret-assignment`, and new `url-embedded-credentials`):
     - `reExplicitSecret` expands the value character class to include Base64 padding (`=`) and common password punctuation (e.g., `!`, `@`, `#`, `$`, `%`, `^`, `&`, `*`, `~`) while excluding whitespace and surrounding quotes.
     - `reURLCredentials` matches URLs with an explicit scheme and authority userinfo containing a colon and non-empty credential before `@` (e.g., `(?i)\b[a-z][a-z0-9+.\-]*://[^/\s:@?#]*:[^/\s@?#]+@`), without matching credential-free URLs or plain email addresses.
     - All fallback regexes use `FindAllStringIndex(text, -1)` and compute 1-based line numbers via `1 + strings.Count(text[:idx[0]], "\n")`, deduplicating by `(RuleID, Line)` and never embedding the matched secret in `Description`.

2. **Unicode-Safe PII Regex Boundaries in Go RE2 (`internal/security/redact.go`)**:
   - Go's `regexp` (RE2) treats only ASCII `[0-9A-Za-z_]` as `\w` for `\b`; Cyrillic letters are `\W`, so `\bинн\b` fails to match Cyrillic text.
   - Therefore, boundary-anchored rules use Unicode character classes and a captured leading boundary group where needed, with a replacement template on `piiRule` (`replacement` such as `"${1}[REDACTED:PHONE]"`):
     - `rePhoneRU`: anchors left with `(^|[^\dA-Za-z_])` (blocking 12+ digit numeric IDs/timestamps containing `8` followed by 10 digits and alphanumeric tokens like `id` + 11 digits) and right with `\b` (blocking trailing digits).
     - `reINN`: anchors left with `(^|[^\p{L}\p{N}])`, matches `(?:инн|inn)`, allows only non-letter/non-digit separators `[^\p{L}\d]{0,8}`, then `\d{10,12}\b`. This prevents false positives on English words like `"beginning"` followed by 10 digits, Cyrillic substrings, and 13+ digit numbers.
     - `reOGRN`: applies the same Unicode-safe left boundary `(^|[^\p{L}\p{N}])(?:огрн|ogrn)[^\p{L}\d]{0,8}\d{13,15}\b`.
     - `reSNILS`: uses `\b\d{3}-\d{3}-\d{3}[\s\-]\d{2}\b` to accept both space (`NNN-NNN-NNN CC`) and hyphen (`NNN-NNN-NNN-CC`) checksum separators while rejecting prefixes/suffixes of longer numeric sequences (`NNNN-NNN-NNN-CC`, `NNN-NNN-NNN-CCC`).
   - `RedactPIIWithStats` preserves exact per-category match counts and deterministic replacement order (`ACCOUNT`, `CARD`, `SNILS`, `PASSPORT`, `OGRN`, `INN`, `EMAIL`, `PHONE`).

3. **Independent Per-Field Notification Sanitization (`internal/notify/dispatcher.go`)**:
   - `Dispatcher.Dispatch` keeps L0 filtering and target resolution, then validates and sanitizes each field independently via a helper calling `d.Scanner.SanitizeForIngestion`:
     1. `ev.EntityID` (trimmed) -> `safeEntityID`
     2. `ev.Title` (trimmed) -> `safeTitle`
     3. `ev.Summary` (full untruncated, trimmed) -> `safeSummary`, then truncated via `truncateRunes(safeSummary, maxSummaryRunes)` ONLY AFTER secret scanning and PII redaction succeed
     4. `ev.WebURL` (trimmed) -> `safeURL`
   - Failure handling (fail-closed):
     - Because `d.Scanner.SanitizeForIngestion` now fails closed on both `nil` and `&security.Scanner{}`, any uninitialized scanner or secret finding in any of the 4 fields immediately increments `d.blockedCount`, writes a `connector.notify` `decision="deny"` audit event, and returns `fmt.Errorf("%w: %s", ErrSecretBlocked, ruleID)` with zero outbound HTTP calls.
     - For `recordAuditDeny`: if `ev.EntityID` itself was blocked or could not be scanned (nil/uninitialized scanner), the audit event uses `"[REDACTED:ENTITY_ID]"` for `SessionID` and `FilePath` so raw secrets or unsanitized PII never enter `audit_events`. Otherwise it uses `safeEntityID` (already verified secret-free and PII-redacted).
     - The `\n`-join / `strings.SplitN(..., "\n", 3)` round-trip and raw-value fallback assignments are removed completely.

## Code Map

- `internal/security/redact.go` -- fail-closed guard on `s == nil || s.detector == nil` in `DetectSecrets`; expanded `reExplicitSecret`; new `reURLCredentials`; 1-based line calculation helper for fallback regex findings; tightened Unicode-safe boundaries for `rePhoneRU`, `reINN`, `reOGRN`, and `reSNILS` (with space/hyphen checksum separator) and template-aware `piiRule` replacement in `RedactPIIWithStats`.
- `internal/security/redact_test.go` -- unit tests for `nil` and `&Scanner{}` fail-closed behavior, Base64/punctuation explicit secrets, URL-embedded credentials, 1-based line numbers, clean URL non-false-positives, SNILS hyphen/space variants, and PII boundary negative cases (12+ digit numeric IDs/timestamps containing `8` + 10 digits, `"beginning"` + 10 digits, overlong INN/OGRN/SNILS).
- `internal/notify/dispatcher.go` -- independent per-field sanitization of `EntityID`, `Title`, full untruncated `Summary` (truncated post-sanitization), and `WebURL`; removal of `\n`-join/`SplitN` and raw-value fallback; fail-closed handling for `nil` and `&security.Scanner{}`; sanitized/redacted `EntityID` in `recordAuditDeny` and `recordAuditAllow`.
- `internal/notify/dispatcher_test.go` -- unit tests for secrets past rune 500 in `Summary`, secrets in `EntityID`/`WebURL`, `nil` and `&security.Scanner{}` fail-closed blocking + audit hygiene, multiline `Title`/`Summary` preserving exact `payload.WebURL`, and PII redaction across all fields including `EntityID` without raw fallback.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

- **2026-12-11 (Pass 1 - Blind Hunter + Edge Case Hunter)**: `intent_gap=0, bad_spec=0, patch=4 (2 high, 1 medium, 1 low), defer=2 (16-digit OGRN matches higher-priority reCard16 intentionally; letter-glued тел+7 edge case), reject=0`.
  - Addressed: (1) excluded JSON/HTML/Markdown URL-terminating delimiters (`"'<>{}[]|\`,;`) from both `reURLCredentials` userinfo classes; (2) extended `reOGRN`/`reINN` keyword alternations to preserve `ОГРНИП`, `OGRNIP`, `ОГРН ИП`, `ИНН/КПП`, `ИНН ЮЛ`, `ИНН ФЛ`, `ИНН ИП` while keeping word/digit boundaries; (3) removed `&` from unquoted `reExplicitSecret` value class to prevent URL query-string false positives; (4) restricted `reSNILS` separator to `[ \t\-]` (preventing cross-newline matches) and added tests for same-line dedup, start-of-string/adjacent `8`-phones, Title secret blocking, WebURL blocked/audit checks, and PII-redacted `safeEntityID` in deny audit events.

## Verification Strategy

All tests are hermetic pure-Go unit tests (no host `~/.ctx`, `.worktrees/`, or external network dependencies; `httptest.NewServer` only for dispatcher tests).

| Scenario | Test |
| --- | --- |
| `security-and-audit`: Найденный секрет блокирует загрузку в OpenViking и промпт на BeforeTurn без раскрытия значения | `internal/security/redact_test.go::TestScannerSanitizeForIngestion` |
| `security-and-audit`: Серверные пакеты изолированы от internal/harness | `ctx agent arch check --dir .` |
| `security-and-audit`: Nil или неинициализированный Scanner блокирует обработку fail-closed | `internal/security/redact_test.go::TestScannerUninitializedFailClosed` |
| `security-and-audit`: Явные секреты с Base64/пунктуацией и учетные данные в URL блокируются с 1-based номером строки | `internal/security/redact_test.go::TestScannerExplicitSecretsURLCredsAndLines` |
| `security-and-audit`: Безопасные URL без учетных данных не вызывают ложных срабатываний | `internal/security/redact_test.go::TestScannerExplicitSecretsURLCredsAndLines` |
| `security-and-audit`: Текст с российскими PII заменяется на стабильные заглушки | `internal/security/redact_test.go::TestScannerSanitizeForIngestion`, `TestRedactPIIWithStats` |
| `security-and-audit`: СНИЛС маскируется как с пробелом, так и с дефисом перед контрольным числом | `internal/security/redact_test.go::TestRedactPIIBoundariesAndSNILS` |
| `security-and-audit`: Длинные числовые ID, английские слова с подстрокой inn и числа неверной длины не маскируются ложно | `internal/security/redact_test.go::TestRedactPIIBoundariesAndSNILS` |
| `owa-and-achat-connectors`: Блокировка исходящего уведомления при попадании секрета в текст | `internal/notify/dispatcher_test.go::TestDispatcher_FailClosedBlocksSecretOutbound` |
| `owa-and-achat-connectors`: Секрет после 500 рун в Summary, в EntityID/WebURL или при неинициализированном Scanner блокирует отправку fail-closed без утечки в audit_events | `internal/notify/dispatcher_test.go::TestDispatcher_FailClosedPerFieldAndScannerState` |
| `owa-and-achat-connectors`: Многострочные Title и Summary с PII очищаются независимо без повреждения WebURL и без отката к сырым значениям | `internal/notify/dispatcher_test.go::TestDispatcher_MultilineAndPerFieldPIIRedaction` |
| `owa-and-achat-connectors`: Безопасный вывод статуса коннекторов без утечки учетных данных | Existing `internal/api` / `internal/notify` connector status tests (`go test -race ./...`) |

Commands to run before completion:
- `go test -race ./internal/security/... ./internal/notify/...`
- `make check`
- `ctx agent spec validate --dir . --change harden-security-scanner-and-notify`
- `ctx agent arch check --dir .`

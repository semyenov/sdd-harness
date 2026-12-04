# Proposed audit.v1 protocol fixture

This fixture fixes the implementation contract for task 2.1; it is not a claim that the current endpoint implements it. Existing authentication resolves a bearer or workspace token to an actor and rejects viewer writes; the existing audit endpoint accepts `{ "events": [...] }` and returns only `accepted`, which is not an audit.v1 acknowledgement.

## Provisioning and authorization

An administrator provisions a cryptographically random UUIDv4 producer ID and a durable server-side binding to an existing non-viewer actor ID before the daemon starts. Provision the same producer ID and actor credential to the daemon over an authenticated administrative channel, separately from the spool; never put the credential in the spool or fixture. The daemon persists its producer ID on its protected durable volume before producing events, and reuses it across restarts. A producer ID is never reassigned to another actor, including after revocation; an administrator may revoke or reactivate its original binding. Token rotation is safe only when the replacement resolves to the same actor. A lost producer identity requires a new binding and operator reconciliation of its old spool, not relabeling outstanding events. Multiple producers may bind to one actor; sharing credentials grants that actor access to all its bound producers, so use dedicated actors when isolation is required. Authentication uses the existing token mechanism; the server additionally checks an active binding to the authenticated actor on every batch. Missing/invalid credentials return 401, a viewer or unbound/revoked producer returns 403. No request-body actor ID or producer ID is itself proof of identity. Administrative provisioning is out of band for this protocol; no public provisioning API is implied.

## Wire and canonical bytes

`POST /api/v1/audit/batch`, content type `application/json`, has exactly `version`, `producer_id`, `batch_id`, and nonempty `events`. `version` is `audit.v1`; producer, batch and event IDs are lowercase hyphenated UUIDv4 strings. Each event has exactly `event_id`, `payload_hash`, and `payload`. IDs are unique within the batch; producer is only at the envelope level. Batch IDs identify a delivery attempt and may change on regrouping; event IDs and payload bytes/hash must remain stable. An acknowledgement is HTTP 200 after commit with exactly `version`, `producer_id`, `batch_id`, and `events`, each acknowledgement event containing exactly `event_id` and `payload_hash`. Event order in acknowledgement is immaterial, but every requested pair must occur exactly once and no extras are allowed.

The payload is the redacted existing AuditEvent object: required string fields `occurred_at`, `actor_id`, `agent_kind`, `session_id`, `phase`, `hook_event`, `decision`; required integer `duration_ms` in [0, 9007199254740991]; optional nonempty string fields `tool_name`, `reason`, `file_path`, `file_sha256`, `command_sha256`. Optional empty strings must be omitted, not encoded as null or empty. No other fields are allowed. `occurred_at` is UTC RFC 3339 with `Z`, whole seconds or 1–9 fractional digits without trailing zeroes; no normalization occurs during hashing. Hash fields, if present, are 64 lowercase hex characters. Payload strings must contain valid Unicode scalar values; no Unicode normalization is performed. Payload content remains subject to redaction and must not contain prompts, credentials, PII or file bodies.

Canonical payload bytes are UTF-8 RFC 8785 JSON Canonicalization Scheme (JCS) applied to the validated payload object only, without BOM or trailing newline. The integer restriction avoids cross-language IEEE-754 precision ambiguity. Detect duplicate object member names before decoding; reject duplicate names, invalid UTF-8, invalid Unicode, unknown members, nulls and invalid types rather than silently coercing or dropping them. `payload_hash` is the lowercase 64-character hexadecimal SHA-256 digest of those exact bytes, without a prefix. Whitespace, member order and equivalent JSON string escapes in the incoming wire representation do not affect the hash. Arrays, floating point values and arbitrary nested objects are not permitted in payloads. Validate and recompute the hash server-side before any write.

## Positive vector

Canonical payload UTF-8 bytes (the following line has no newline in the hash):

```json
{"actor_id":"a","agent_kind":"x","decision":"allow","duration_ms":0,"hook_event":"pre","occurred_at":"2025-01-01T00:00:00Z","phase":"implementation","session_id":"s"}
```

SHA-256: `8d6b3c1878a4a3feed77e0d5d4b5e3ce01d465ce3478633663a6bb089d762c50`.

Request (member ordering is intentionally noncanonical):

```json
{"version":"audit.v1","producer_id":"11111111-1111-4111-8111-111111111111","batch_id":"22222222-2222-4222-8222-222222222222","events":[{"event_id":"33333333-3333-4333-8333-333333333333","payload_hash":"8d6b3c1878a4a3feed77e0d5d4b5e3ce01d465ce3478633663a6bb089d762c50","payload":{"occurred_at":"2025-01-01T00:00:00Z","actor_id":"a","agent_kind":"x","session_id":"s","phase":"implementation","hook_event":"pre","decision":"allow","duration_ms":0}}]}
```

Committed response:

```json
{"version":"audit.v1","producer_id":"11111111-1111-4111-8111-111111111111","batch_id":"22222222-2222-4222-8222-222222222222","events":[{"event_id":"33333333-3333-4333-8333-333333333333","payload_hash":"8d6b3c1878a4a3feed77e0d5d4b5e3ce01d465ce3478633663a6bb089d762c50"}]}
```

## Required protocol tests

* Reorder payload members or encode `allow` as `\u0061llow`: same canonical bytes and digest. Changing decision to `deny` while retaining the old hash is rejected with HTTP 400 and no writes. Different Unicode normalization forms are distinct payloads.
* Reject malformed IDs or hashes, unsupported versions, duplicate JSON names, duplicate event IDs, unknown fields, invalid timestamps, empty optional strings, nulls, and mixed producer representations with HTTP 400 and no writes. Do not downgrade legacy requests.
* Retry the positive request after a lost response: return the same complete acknowledgement and retain exactly one stored `(producer_id,event_id)` record. A different authorized producer can use the same event ID and a different payload. For an existing producer/event pair with a different recomputed hash, return HTTP 409 and roll back every new event in that batch, including under concurrent submissions. No error response is an acknowledgement.
* Revoke the binding or use another actor: reject with 403 and no writes; a missing credential returns 401. Rotate a credential to the same actor and retry successfully. Exercise shared-actor access explicitly.
* Force storage failure before commit: return non-2xx, with no partial records or acknowledgement. Success is emitted only after atomic commit, including idempotent rows. Check a multi-event batch with one collision is entirely rolled back.
* A daemon retains its entire batch for generic 2xx, malformed JSON, unsupported version, wrong producer/batch, missing, extra or duplicate acknowledgement events, or mismatched hashes; it removes records only for a complete exact match. Repeat after restart and response loss.

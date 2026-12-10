# Go 1.25+ Security Hardening Specification

## ADDED Requirements

### Requirement: OS-level directory confinement for audit spool markers and events

`AuditSpool` SHALL use `os.OpenRoot` (closing the root handle via `defer root.Close()`) for reading, writing, and removing files inside `markersDir` and `eventsDir` so that path traversal and symlink escapes are rejected at the OS boundary.

#### Scenario: Path traversal in WritePendingMarker is rejected
- GIVEN an initialized `AuditSpool`
- WHEN `WritePendingMarker` is called with an `ActionID` containing path traversal segments (e.g. `../escape`)
- THEN `WritePendingMarker` returns a non-nil error
- AND no file is created outside `markersDir`

#### Scenario: Symlink escape inside markersDir is rejected on read
- GIVEN an initialized `AuditSpool` and a symlink inside `markersDir` pointing to a file outside `markersDir`
- WHEN `UnresolvedMarkers` or `ScanUnresolvedMarkers` reads `markersDir`
- THEN the symlinked file outside `markersDir` is rejected by `os.Root`
- AND `ScanUnresolvedMarkers` fails closed by blocking sessions

#### Scenario: Symlink escape inside eventsDir is rejected on flush
- GIVEN an initialized `AuditSpool` and a symlink inside `eventsDir` pointing to a file outside `eventsDir`
- WHEN `FlushOnce` reads `eventsDir`
- THEN `FlushOnce` returns a non-nil error without reading the target outside `eventsDir`

### Requirement: Defense-in-depth cross-origin protection for HTTP API and Web UI

`NewRouter` SHALL attach Go 1.25 `http.NewCrossOriginProtection()` as middleware on the router while preserving existing `X-CSRF-Token` validation for cookie-authenticated sessions.

#### Scenario: Cross-site POST request is rejected with 403 Forbidden
- GIVEN a router created by `NewRouter`
- WHEN a `POST` request arrives with `Sec-Fetch-Site: cross-site`
- THEN the server responds with HTTP `403 Forbidden`

#### Scenario: Same-origin POST request is allowed past cross-origin protection
- GIVEN a router created by `NewRouter`
- WHEN a `POST` request arrives with `Sec-Fetch-Site: same-origin`
- THEN `http.CrossOriginProtection` allows the request to reach downstream handlers

#### Scenario: Non-browser POST request without Sec-Fetch-Site or Origin is allowed past cross-origin protection
- GIVEN a router created by `NewRouter`
- WHEN a `POST` request arrives without `Sec-Fetch-Site` or `Origin` headers
- THEN `http.CrossOriginProtection` allows the request to reach downstream handlers

# Design: Go 1.25+ Security Hardening (`os.OpenRoot` & `http.CrossOriginProtection`)

## 1. `os.OpenRoot` Containment in `internal/harness/audit_spool.go`

- Introduce small helpers backed by `os.OpenRoot(dir)` (always closing via `defer root.Close()`):
  - `readFileInDir(dir, name string) ([]byte, error)`: opens `root, err := os.OpenRoot(dir)`, calls `root.ReadFile(name)`.
  - `removeFileInDir(dir, name string) error`: opens `root, err := os.OpenRoot(dir)`, calls `root.Remove(name)`.
  - `writeFileDurableInDir(dir, name string, data []byte, perm os.FileMode) error`: opens `root, err := os.OpenRoot(dir)`, creates a unique temp file inside `root` via `root.OpenFile(tmpName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)`, writes, `Sync()`s, `Close()`s, and atomically `root.Rename(tmpName, name)`, then calls `syncDir(dir)`.
- Use these `os.Root`-confined helpers for all file reads, writes, and removals inside `s.markersDir` and `s.eventsDir`:
  - `ScanUnresolvedMarkers`
  - `MatchPendingMarker`
  - `MatchPendingMarkerInSubtree`
  - `WritePendingMarker`
  - `enqueueLocked`
  - `ResolvePendingMarker`
  - `ReconcileAuditGap`
  - `hasUnresolvedMarkersLocked`
  - `UnresolvedMarkers`
  - `FlushOnce`
- Because `os.Root` enforces directory confinement in the OS kernel (e.g. `openat2`/`O_NOFOLLOW` semantics), any relative traversal (`../...`) or symlink pointing outside `markersDir`/`eventsDir` fails immediately.

## 2. `http.CrossOriginProtection` Middleware in `internal/api/server.go`

- In `NewRouter(deps Dependencies)`, instantiate `cop := http.NewCrossOriginProtection()` and register `r.Use(cop.Handler)` early in the middleware stack (after `Recoverer` and `RequestID`).
- Behavior of `http.CrossOriginProtection`:
  - Safe methods (`GET`, `HEAD`, `OPTIONS`) are always allowed.
  - Non-browser requests without `Sec-Fetch-Site` and `Origin` headers (e.g., CLI, curl, Go `http.Client`, existing unit tests) are allowed.
  - Browser requests with `Sec-Fetch-Site: same-origin` or `Sec-Fetch-Site: none` are allowed.
  - Browser mutating requests (`POST`, `PUT`, `PATCH`, `DELETE`) with `Sec-Fetch-Site: cross-site` (or untrusted cross-origin `Origin`) are rejected with `403 Forbidden`.
- The existing `X-CSRF-Token` check in the Huma middleware remains intact for cookie-authenticated mutating requests.

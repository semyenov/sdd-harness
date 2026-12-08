# Design: Синхронизация `/team` -> OpenViking ACL и операторские бэкапы `.ovpack`

## Architecture

1. **`internal/openviking/acl_pack.go`:**
   - `ACLAdmin`:
     - `SyncActor(ctx, account, actorID, ovRole string, active bool) error`: при `active=true` вызывает `AdminRegisterUser` (идемпотентно при 409/already_exists обновляет через `AdminSetRole`), при `active=false` вызывает `AdminRemoveUser` (идемпотентно при 404).
     - `GetACL(ctx, vikingURI string) (map[string]any, error)`: валидирует URI под `viking://resources`, вызывает `sdk.ACL`.
     - `GrantACL(ctx, vikingURI, principal, level string) error` и `RevokeACL(ctx, vikingURI, principal string) error`: валидируют URI, `principal` и `level` (`read`/`write`/`manage`).
   - `PackManager`:
     - `BackupOVPack(ctx, destPath string, includeVectors bool) (string, error)` -> `sdk.BackupOVPack`.
     - `RestoreOVPack(ctx, srcPath, onConflict, vectorMode string) (string, error)` -> `sdk.RestoreOVPack`.
   - `ValidateOVPackFilename(name string) (string, error)`: разрешает только безопасное базовое имя `^[a-zA-Z0-9._-]+\.ovpack$` (без `/`, `\`, `..`).
2. **`internal/api/openviking_acl_backup.go`:**
   - Каталог бэкапов по умолчанию: `filepath.Join(os.TempDir(), "sdd-ovpack")` (или `SDD_OVPACK_DIR` из env); имя файла проходит `ValidateOVPackFilename`.
   - `GET /api/v1/openviking/acl?uri=...`: любой активный аутентифицированный актор.
   - `POST /api/v1/openviking/acl/sync-actors`, `acl/grant`, `acl/revoke`, `backup`, `restore`: `requireAdminHumanActor`, `WithSystemPublisher(ctx)` и `InsertAuditEvents` (`openviking.acl.sync`, `openviking.acl.grant`, `openviking.acl.revoke`, `openviking.backup`, `openviking.restore`, `audience=team`).
3. **`internal/ctxclient/openviking_acl_backup.go` и `cmd/ctx/ov_acl_backup_cmd.go`:**
   - Операторские команды `ctx ov-admin ...` (не входят в `AgentCmd`).

## Code Map

- `internal/openviking/acl_pack.go` & `acl_pack_test.go` — `ACLAdmin`, `PackManager`, валидаторы и unit-тесты.
- `internal/api/openviking_acl_backup.go` & `openviking_acl_backup_test.go` — Huma v2 маршруты, RBAC/executor/path-traversal тесты и аудит.
- `internal/api/server.go` — вызов `registerOpenVikingACLBackupRoutes(humaAPI, deps)`.
- `internal/ctxclient/openviking_acl_backup.go` — HTTP-клиент.
- `cmd/ctx/ov_acl_backup_cmd.go` & `cmd/ctx/main.go` — операторская команда `ctx ov-admin`.

## Spec Change Log
<!-- Append-only -->

## Review Triage Log
<!-- Append-only -->

## Verification Strategy

- `go test -race ./internal/openviking/... ./internal/api/... -run "TestACL|TestOVPack|TestOpenVikingACL"`
- `go build ./...`, `go vet ./...`
- `ctx agent spec validate --dir <wt> --change ov-acl-sync-and-backup`

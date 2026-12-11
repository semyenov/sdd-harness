# Design: Fix OpenViking BatchWrite root_uri Resolution

## Context

In OpenViking:
- `_validate_batch_root("viking://resources")` fails because `parts == ["resources"]`.
- `_validate_batch_root("viking://resources/<seg>")` succeeds as long as the directory exists (`stat.isDir == True`).

## Decision

Add a helper `resolveBatchRootURI(cleanRoot, itemURI string) string` in `internal/openviking/batch.go`:
- If `cleanRoot != "viking://resources"`, keep `cleanRoot` unchanged.
- If `cleanRoot == "viking://resources"`, extract the first path segment after `"viking://resources/"` from `itemURI` (e.g. `viking://resources/architecture/adr/ADR-0001.md` -> `viking://resources/architecture`) and group operations by their resolved root (in deterministic sorted order).
- Before sending chunks for a resolved root, call `sdk.Mkdir(opCtx, groupRoot)` (best-effort, ignoring already-exists/409 errors) so `_validate_batch_root`'s `isDir` check passes on first sync.

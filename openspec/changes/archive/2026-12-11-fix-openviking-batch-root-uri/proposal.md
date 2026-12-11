# Proposal: Fix OpenViking BatchWrite root_uri Resolution

## Why

OpenViking `ContentWriteCoordinator._validate_batch_root` rejects `root_uri="viking://resources"` with `HTTP 400 INVALID_ARGUMENT` (`"batch-write root must be inside a resource directory"`) and also requires `root_uri` to be an existing directory. All callers of `Client.BatchPutResources` (`git/sync.go`, `confluence/client.go`, `watchdog.go`, `routes_sources.go`) pass `"viking://resources"`, causing every batch write to fail with `HTTP 400 INVALID_ARGUMENT`.

## What Changes

1. Update `Client.BatchPutResources` in `internal/openviking/batch.go` so that when `rootURI` is `"viking://resources"`, operations are grouped by their first subdirectory under `viking://resources/` (e.g. `viking://resources/repos`), ensuring that directory exists via `sdk.Mkdir` (ignoring already-exists errors) before calling `sdk.BatchWrite` with that subdirectory as `root_uri`.
2. Update `internal/openviking/batch_busy_test.go` to verify that `BatchPutResources` resolves `root_uri` to `viking://resources/<first-segment>` and creates the directory when `rootURI == "viking://resources"`.

## Impact

- Affected code: `internal/openviking/batch.go`, `internal/openviking/batch_busy_test.go`.
- Unblocks all 15 Git repositories, ADR indexing, Confluence sync, and watchdog recovery.

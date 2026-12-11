# Proposal: Fix OpenViking BatchWrite DeferProcessing with Tags

## Why

OpenViking `ContentWriteCoordinator._batch_write` rejects `defer_processing=true` when any operation includes `tags` or `acl`, returning `HTTP 400 INVALID_ARGUMENT` (`"defer_processing does not support tags or ACL updates"`). Because `Client.BatchPutResources` in `internal/openviking/batch.go` sends both `Tags: extractSafeTags(it.Meta)` and `DeferProcessing: true`, every Git source sync fails with `HTTP 400 INVALID_ARGUMENT` and never publishes documents or ADRs.

## What Changes

1. Update `Client.BatchPutResources` in `internal/openviking/batch.go` to set `DeferProcessing: false` (retaining `Wait: &waitFalse` for asynchronous processing while allowing `Tags`).
2. Add a regression test in `internal/openviking/batch_busy_test.go` asserting that `BatchPutResources` sends `defer_processing: false` when operations contain tags.

## Impact

- Affected code: `internal/openviking/batch.go`, `internal/openviking/batch_busy_test.go`.
- Unblocks Git source sync for all 15 registered repositories and ADR indexing.

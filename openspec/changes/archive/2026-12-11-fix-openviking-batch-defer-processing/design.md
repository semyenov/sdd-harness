# Design: Fix OpenViking BatchWrite DeferProcessing with Tags

## Context

`Client.BatchPutResources` calls `sdk.BatchWrite` with `Wait: &waitFalse` and `DeferProcessing: true`, while also attaching `Tags: extractSafeTags(it.Meta)` to each `BatchWriteOperation`.

OpenViking enforces:
```python
if defer_processing and has_tags_or_acl:
    raise InvalidArgumentError("defer_processing does not support tags or ACL updates")
```

## Decision

Set `DeferProcessing: false` in `ovsdk.BatchWriteOptions` inside `Client.BatchPutResources`. Keeping `Wait: &waitFalse` preserves non-blocking asynchronous indexing on the OpenViking side while permitting tag metadata on batch writes.

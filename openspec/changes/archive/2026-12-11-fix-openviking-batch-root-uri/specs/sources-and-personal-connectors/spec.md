# Capability: sources-and-personal-connectors (delta)

## MODIFIED Requirements

### Requirement: OpenViking batch resource publishing compatibility

`openviking.Client.BatchPutResources` MUST resolve `root_uri="viking://resources"` to each operation group's first subdirectory under `viking://resources/` (and ensure that directory exists) before invoking `sdk.BatchWrite`, so OpenViking `_validate_batch_root` accepts the request.

#### Scenario: BatchPutResources resolves top-level resources root to subdirectory root

- **GIVEN** a `BatchResource` with URI `viking://resources/architecture/adr/ADR-0001.md`
- **WHEN** `Client.BatchPutResources` is called with `rootURI = "viking://resources"`
- **THEN** `Client.BatchPutResources` ensures `viking://resources/architecture` exists and sends `root_uri: "viking://resources/architecture"` in `POST /api/v1/content/batch-write`
- **AND** `BatchPutResources` returns `nil` on HTTP 200

# Capability: sources-and-personal-connectors (delta)

## MODIFIED Requirements

### Requirement: OpenViking batch resource publishing compatibility

`openviking.Client.BatchPutResources` MUST send `defer_processing: false` when publishing tagged resources via `sdk.BatchWrite` so OpenViking does not reject the batch with `HTTP 400 INVALID_ARGUMENT`.

#### Scenario: BatchPutResources publishes tagged resources without defer_processing

- **GIVEN** a `BatchResource` with metadata tags (`source=git`)
- **WHEN** `Client.BatchPutResources` sends the `POST /api/v1/content/batch-write` request
- **THEN** the request payload has `wait: false`, `defer_processing: false`, and includes the safe tags
- **AND** `BatchPutResources` returns `nil` on HTTP 200

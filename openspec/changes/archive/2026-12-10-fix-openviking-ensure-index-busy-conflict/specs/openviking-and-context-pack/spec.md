## MODIFIED Requirements

### Requirement: Idempotent Directory Index Trigger on ResourceBusyError

`Client.EnsureDirectoryIndex` (`internal/openviking`) SHALL treat HTTP `409` (`ResourceBusyError` / `CONFLICT`) responses from `/api/v1/content/ensure_directory_index` as benign (`nil` error) while continuing to return errors on `5xx` or network failures.

#### Scenario: 409 ResourceBusyError returns nil
- **GIVEN** an OpenViking server returning HTTP `409` with `ResourceBusyError` for `/api/v1/content/ensure_directory_index`
- **WHEN** `Client.EnsureDirectoryIndex` is called
- **THEN** it returns `nil`.

#### Scenario: 500 Internal Server Error still fails
- **GIVEN** an OpenViking server returning HTTP `500` for `/api/v1/content/ensure_directory_index`
- **WHEN** `Client.EnsureDirectoryIndex` is called
- **THEN** it returns a non-nil error.

## MODIFIED Requirements

### Requirement: Modular Thread Bundle Loading Service

Task thread bundle loading SHALL be encapsulated in `internal/service` behind a narrow `ThreadStore` interface, and `internal/api` MUST delegate thread data loading to `internal/service` without changing rendered thread behavior.

#### Scenario: Missing task returns ErrNotFound
- **GIVEN** a `ThreadStore` where `GetTask` returns `store.ErrNotFound`
- **WHEN** `ThreadService.LoadThreadBundle` is called
- **THEN** it returns `store.ErrNotFound` without querying dependent thread tables.

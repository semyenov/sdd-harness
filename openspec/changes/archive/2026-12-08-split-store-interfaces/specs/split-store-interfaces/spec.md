# Capability: split-store-interfaces

## ADDED Requirements

### Requirement: Композитные ролевые интерфейсы в `internal/store`
When пакеты обращаются к `internal/store`, они SHALL иметь доступ к узким ролевым интерфейсам (`ActorStore`, `SourceMaterialStore`, `SpecProposalStore`, `TaskMailStore`, `ActionPageStore`, `LeaseHandoffStore`, `ReliabilityStore`, `EventStreamStore`), из которых без изменения набора методов собран `Repository`.

#### Scenario: `*PGStore` и `*MemoryStore` удовлетворяют всем ролевым интерфейсам и проходят тесты с `-race`
- **GIVEN** декомпозированный `internal/store/interface.go`
- **WHEN** выполняется `go build ./...`, `go vet ./...` и `go test -race ./internal/store/...`
- **THEN** весь проект компилируется без изменений в вызывающем коде, а тесты `internal/store` проходят без ошибок

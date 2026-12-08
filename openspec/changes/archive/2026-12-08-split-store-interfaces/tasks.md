# Tasks: split-store-interfaces

- [x] 1. Разбить `Repository` в `internal/store/interface.go` на композитные ролевые интерфейсы (`ActorStore`, `SourceMaterialStore`, `SpecProposalStore`, `TaskMailStore`, `ActionPageStore`, `LeaseHandoffStore`, `ReliabilityStore`, `EventStreamStore`) с compile-time проверками для `*PGStore` и `*MemoryStore`
- [x] 2. Прогнать `go build ./...`, `go vet ./...`, `go test -race -count=1 ./internal/store/...` и `ctx agent spec validate`

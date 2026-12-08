# Design: Ролевые интерфейсы `internal/store`

## Architecture

В `internal/store/interface.go` существующий набор методов `Repository` группируется в 8 узких ролевых интерфейсов (`ActorStore`, `SourceMaterialStore`, `SpecProposalStore`, `TaskMailStore`, `ActionPageStore`, `LeaseHandoffStore`, `ReliabilityStore`, `EventStreamStore`), а `Repository` встраивает их все целиком. Множество методов `Repository` остается побитово идентичным.

## Code Map

- `internal/store/interface.go` — ролевые интерфейсы, композитный `Repository`, compile-time assertions для `*PGStore` и `*MemoryStore`.

## Spec Change Log
<!-- Append-only -->

## Review Triage Log
<!-- Append-only -->

## Verification Strategy

- `go build ./...`, `go vet ./...`, `go test -race -count=1 ./internal/store/...`
- `ctx agent spec validate --dir <wt> --change split-store-interfaces`

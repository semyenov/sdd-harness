---
wave: 3
depends_on: []
owned_paths:
  - internal/store/
---

# Proposal: Декомпозиция монолитного `store.Repository` на ролевые интерфейсы (`split-store-interfaces`)

## Why

`internal/store/interface.go` содержит единый монолитный интерфейс `Repository` с десятками методов из разных доменов (акторы, источники и материалы, спецификации и предложения, задачи и почта, страницы действий, worktree leases и handoffs, аудит/надежность, поток событий). Разделение на узкие, композитные ролевые интерфейсы делает зависимости сервисов явными, упрощает мокирование в тестах и готовит дальнейшее разделение `store/postgres` и `store/memory`.

## What Changes

1. В `internal/store/interface.go` выделить узкие ролевые интерфейсы:
   - `ActorStore`
   - `SourceMaterialStore`
   - `SpecProposalStore`
   - `TaskMailStore`
   - `ActionPageStore`
   - `LeaseHandoffStore`
   - `ReliabilityStore`
   - `EventStreamStore`
2. Собрать `type Repository interface` как композицию этих интерфейсов (плюс `Ping`), сохранив 100% обратную совместимость для всех реализаций (`*PGStore`, `*MemoryStore`) и всех вызывающих пакетов.
3. Добавить compile-time проверки (`var _ ... = (*PGStore)(nil)` и `(*MemoryStore)(nil)`).

## Boundaries & Constraints

- **Always:** строго нулевое изменение сигнатур методов, поведения `PGStore`/`MemoryStore` и контрактов `Repository`; `go test -race ./internal/store/...` обязан проходить полностью.
- **Ask First:** изменение сигнатур существующих методов `Repository`.
- **Never:** не удалять и не переименовывать существующие методы `Repository`.

## Non-Goals

- Физический перенос `PGStore` и `MemoryStore` в подпакеты (выполняется следующим шагом после стабилизации ролевых интерфейсов).

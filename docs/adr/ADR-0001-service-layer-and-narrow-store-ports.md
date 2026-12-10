---
title: Сервисный слой и узкие порты хранилища
status: accepted
scope: service
affects_c4:
  - service
  - store
  - api
  - mcp
---
# ADR-0001: Сервисный слой и узкие порты хранилища

## Контекст и постановка проблемы

Транспортные обработчики в `internal/api` (Huma v2 REST API и SSR Web UI) и `internal/mcp` (Streamable HTTP MCP) исторически работали напрямую с монолитным интерфейсом `store.Repository`. Из-за этого в точках входа дублировалась доменная и охранная логика: проверки RBAC, fail-closed сканирование секретов, редактирование PII, запись аудита, публикация событий, а также сборка и кеширование агрегатов для `/inbox` и страниц тредов задач (`/tasks/{id}`).

Композитный интерфейс `store.Repository` в `internal/store/interface.go` объединяет все операции персистентности control-plane поверх PostgreSQL 17 (`PGStore`) и in-memory реализации (`MemoryStore`). Прямая зависимость бизнес-логики от `store.Repository` усложняла модульное тестирование и повышала риск расхождения инвариантов безопасности между HTTP API и MCP-инструментами.

## Принятое решение

Принята трехуровневая схема разграничения ответственности между транспортом, доменной оркестрацией и хранилищем:

1. **Декомпозиция `store.Repository` на ролевые доменные порты (`internal/store/interface.go`):** `ActorStore`, `SourceMaterialStore`, `SpecProposalStore`, `TaskMailStore`, `ActionPageStore`, `LeaseHandoffStore`, `AgentSessionRepository`, `ReliabilityStore`, `EventStreamStore`, `RepositoryRegistryStore`, `ADRStore` с compile-time проверками для `*PGStore` и `*MemoryStore`.
2. **Выделение доменных сервисов в `internal/service`:**
   - `ProposalService` (`internal/service/proposal_service.go`) поверх `store.SpecProposalStore`, `store.EventStreamStore`, `AuditEventWriter` и `*security.Scanner`.
   - `InboxService` (`internal/service/inbox_service.go`) поверх узкого порта `InboxStore`.
   - `ThreadService` (`internal/service/thread_service.go`) поверх узкого порта `ThreadStore`.
3. **Тонкий транспортный слой (`internal/api`, `internal/mcp`):** извлечение контекста аутентификации, делегирование в `internal/service` и трансляция доменных ошибок в HTTP/MCP ответы.

## Последствия

- Единые инварианты безопасности и аудита между REST API и MCP.
- Компактные юнит-тесты в `internal/service/*_test.go` без мока 91 метода `store.Repository`.
- Чистый граф зависимостей C4 (`openspec/architecture.yaml`).

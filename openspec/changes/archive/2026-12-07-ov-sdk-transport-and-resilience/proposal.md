# Proposal: Миграция internal/openviking на официальный Go SDK (sdk/go) и отказоустойчивость

## Why

Текущий клиент `internal/openviking/client.go` реализован вручную поверх `net/http` для 4 эндпоинтов с единым 30-секундным таймаутом, без `RequestID`-корреляции, без `CloseIdleConnections`, без `Abstract`/`Overview`/`Read`/`Rm`/`Stat`/`Relations`/`WaitProcessed` и с retry на `409 path_busy` только в `PutResource` (без jitter). Это блокирует внедрение L0/L1/L2 контекста, удаление отозванных материалов и защиту от зависаний OpenViking на пути `BeforeTurn`.

## What Changes

- Подключить официальный Go SDK `github.com/volcengine/OpenViking/sdk/go` строго внутри пакета `internal/openviking` (без утечки SDK-типов в остальные пакеты и с нулевым влиянием на `cmd/harness-hook`).
- Сохранить обратную совместимость интерфейсов `Publisher`, `Searcher`, `SkillPublisher` и добавить узкие опциональные интерфейсы: `TieredReader` (`Abstract`, `Overview`, `Read`), `Deleter` (`Rm`), `RelationManager` (`Relations`, `Link`, `Unlink`), `Browser` (`Stat`, `Ls`, `Tree`, `Grep`, `Glob`) и `SyncWaiter` (`WaitProcessed`) с собственными доменными DTO.
- Внедрить сквозную корреляцию `RequestID` через `context.Context` и `sdk.WithOptions(ClientOptions{RequestID: ...})` (из HTTP-middleware `control-plane` и `job.ID` River-воркеров), настраиваемые `OPENVIKING_ACCOUNT`/`OPENVIKING_USER`/`OPENVIKING_ACTOR_PEER_ID` и `defer ovClient.CloseIdleConnections()` в `cmd/control-plane/main.go`.
- Разделить таймауты по классам операций (`Health <= 1s`, `Find`/`Abstract`/`Overview <= 2s`, `Put`/`Rm <= 15s`, `WaitProcessed <= 30s`), ввести общий `doWithPathBusyRetry` (exponential backoff + jitter на `409 path_busy`), типизированные ошибки (`ErrPathBusy`, `ErrNotFound`, `ErrUnavailable`) и легковесный circuit breaker для fast-fail деградации.
- Централизовать `validateResourceURI` (строгий префикс `viking://resources/`, запрет `..`, `//`, управляющих символов и удаления корня `viking://resources/`) для всех мутирующих операций.

## Boundaries & Constraints

- **Always:**
  - Изолировать `github.com/volcengine/OpenViking/sdk/go` строго в `internal/openviking`; `cmd/harness-hook` MUST оставаться исключительно на стандартной библиотеке Go (`< 5 ms`).
  - Проверять префикс `viking://resources/` на всех мутирующих операциях (`PutResource`, `Rm`, `Link`, `Unlink`) и сохранять `isSafeTagToken` для тегов.
  - Санитизировать тексты ошибок клиента (не включать сырые тела документов, токены и секреты).
- **Ask First:**
  - Изменение бизнес-логики `contextpack`, схемы БД или правил ACL Docker-сети (вынесено в Волны 2–4).
  - Добавление вызовов OpenViking `Sessions` / auto-memory.
- **Never:**
  - Не вызывать `CloseIdleConnections()` на derived-клиентах из `WithOptions`.
  - Не логировать `APIKey`, сырые тела ресурсов или промпты.

## Non-Goals

- Удаление отозванных материалов из `RevokeMaterial` (Волна 2: `ov-revocation-cleanup-and-reconcile`).
- Кэширование L0/L1 в PostgreSQL, RRF и изменения `contextpack`/CLI/Web UI (Волна 3: `ov-tiered-context-and-relations`).
- Изоляция `agent-host` и серверная подстановка пользовательских ролей из `actorFromCtx` (Волна 4: `ov-acl-and-proxy-hardening`).

# Proposal: Надежное удаление отозванных материалов (Rm), актуализация L0/L1 и WaitProcessed

## Why

Сейчас `RevokeMaterial` меняет только `exposure = 'revoked'` в PostgreSQL, но не удаляет ресурс из OpenViking и не пересобирает `.abstract.md`/`.overview.md` родительской директории. Из-за этого отозванные документы зашумляют top-K векторного поиска и остаются в L0/L1 каталогах. Кроме того, фоновые воркеры не дожидаются завершения индексации через `WaitProcessed`, а `confluence.Sync` в отличие от `gitsource.Sync` не публикует обзоры директорий.

## What Changes

- Расширить `publication_intents` / `uri_ownership` и `RevokeMaterial` (`PGStore` и `MemoryStore`) транзакционной постановкой намерения удаления проекции (`pending_delete`) с сохранением `desired_generation`, чтобы задержавшаяся запись или `republish_openviking` не могли восстановить отозванный материал.
- Обновить `ReconcileAuthoritativeProjections` и `ReconcilePublicationsWorker` (`internal/jobs/sync_worker.go`): обрабатывать `pending_delete` через `openviking.Deleter.Rm` (идемпотентно при `404`), пересобирать `.abstract.md`/`.overview.md` родительской директории и переводить намерение в `degraded` при недоступности OpenViking без отката отзыва в PostgreSQL.
- Вызвать `PublishDirectoryOverviews` в `confluence.Sync` (`internal/sources/confluence/client.go`) по аналогии с `gitsource.Sync`.
- Вызывать `openviking.SyncWaiter.WaitProcessed` (с ограниченным таймаутом `<= 30s`) один раз в конце пакетной синхронизации в фоновых воркерах (`gitsource.Sync`, `confluence.Sync`, `ReconcilePublicationsWorker`) — строго вне синхронных HTTP-хэндлеров.

## Boundaries & Constraints

- **Always:**
  - Отзыв материала в PostgreSQL (`exposure='revoked'`) MUST фиксироваться немедленно и независимо от доступности OpenViking.
  - Сохранять 100% паритет поведения `PGStore` и `MemoryStore` (включая обратимую миграцию Goose Up/Down при изменении схемы).
  - Никогда не вызывать `WaitProcessed` на синхронных HTTP-путях (`approveProposalCore`, `POST /api/v1/sources/sync`, `POST /api/v1/context/pack`).
- **Ask First:**
  - Изменение формата `ContextPack` или UI `/specs` (вынесено в Волну 3).
  - Рекурсивное удаление целых директорий `viking://resources/*`.
- **Never:**
  - Не откатывать `RevokeMaterial` в PostgreSQL при ошибке OpenViking.
  - Не восстанавливать `revoked`-материал при повторном `republish_openviking`.

## Non-Goals

- Замена HTTP-транспорта на `sdk/go` (Волна 1: `ov-sdk-transport-and-resilience`).
- Кэширование L0/L1 в `material_versions` и гибридный RRF (Волна 3: `ov-tiered-context-and-relations`).
- Изменение Docker/ACL-конфигурации OpenViking (Волна 4: `ov-acl-and-proxy-hardening`).

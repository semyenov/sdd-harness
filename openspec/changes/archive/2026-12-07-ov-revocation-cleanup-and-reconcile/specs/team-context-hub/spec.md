# Capability: team-context-hub

## ADDED Requirements

### Requirement: Надежное удаление отозванных проекций из OpenViking и актуализация обзоров
When `RevokeMaterial` marks a material as `revoked` in PostgreSQL, `control-plane` SHALL atomically record a deletion intent, SHALL NOT roll back the PostgreSQL revocation if OpenViking is unavailable, and `ReconcileAuthoritativeProjections` SHALL delete the corresponding `viking://resources/` projection via `openviking.Deleter.Rm`, rebuild parent directory `.abstract.md`/`.overview.md` overviews, and prevent `republish_openviking` from re-publishing revoked materials.

#### Scenario: Отзыв материала удаляет проекцию в OpenViking и обновляет обзор каталога
- **GIVEN** активный материал в зоне `confirmed`, опубликованный в `viking://resources/git/repo/doc.md`
- **WHEN** вызывается `RevokeMaterial` и выполняется `ReconcileAuthoritativeProjections`
- **THEN** материал немедленно скрывается в PostgreSQL, `Deleter.Rm` удаляет `viking://resources/git/repo/doc.md`, родительские `.abstract.md`/`.overview.md` пересобираются без этого документа, а повторный `republish_openviking` не восстанавливает его.

#### Scenario: Сходимость удаления после временной недоступности OpenViking
- **GIVEN** OpenViking временно недоступен во время `RevokeMaterial`
- **WHEN** `RevokeMaterial` завершается, а затем OpenViking восстанавливается и запускается `ReconcilePublicationsWorker`
- **THEN** отзыв остается зафиксированным в PostgreSQL, намерение удаления сначала помечается `degraded`, а после восстановления OpenViking ресурс удаляется через `Rm` и намерение переходит в `published`/`deleted`.

### Requirement: Фоновая синхронизация индексации через WaitProcessed и обзоры Confluence
When a background sync worker (`gitsource.Sync`, `confluence.Sync`, or `ReconcilePublicationsWorker`) publishes one or more resources to OpenViking, the worker SHALL publish directory overviews (including for Confluence) and SHALL invoke `openviking.SyncWaiter.WaitProcessed` with a bounded timeout (`<= 30s`) strictly off synchronous HTTP request paths.

#### Scenario: Фоновый батч вызывает WaitProcessed без блокировки HTTP и без отката Postgres
- **GIVEN** фоновая синхронизация Git или Confluence опубликовала обновленные ресурсы, а `SyncWaiter.WaitProcessed` возвращает `ErrorCount > 0`
- **WHEN** воркер завершает пакетную синхронизацию
- **THEN** `PublishDirectoryOverviews` и `WaitProcessed` вызываются один раз в конце батча, ошибка логируется санитизированно без сырого содержимого, а зафиксированные в PostgreSQL материалы сохраняются.

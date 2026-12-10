# Proposal: CLI-управление репозиториями (`ctx repo add/list/sync`) и `--dry-run` предпросмотр индексации и PII

## Проблема

Сейчас в `ctx-serve` уже реализованы HTTP-эндпоинты управления Git-источниками (`GET /api/v1/sources`, `POST /api/v1/sources`, `POST /api/v1/sources/sync`) и движок синхронизации `internal/sources/git/sync.go` с фильтрацией по `allowlist`, поддержкой `.ctxignore`, fail-closed сканированием секретов и маскированием PII.

Однако в клиентском CLI `ctx` отсутствуют:
1. Удобные команды для регистрации, просмотра и синхронизации Git-источников (`ctx repo add`, `ctx repo list`, `ctx repo sync`). Текущий `ctx repo` в `cmd/ctx/main.go` привязан напрямую к `AgentRepoCmd` (реестр манифестов `openspec/architecture.yaml` и C4-граф), поэтому оператор вынужден регистрировать Git-репозитории ручными `curl`-запросами к `/api/v1/sources`.
2. Режим безопасного предпросмотра `--dry-run`, позволяющий до реальной отправки в `ctx-serve` / OpenViking проверить, какие `.md`-файлы попадут в индекс, какие будут исключены правилами `allowlist` или `.ctxignore`, какие будут заблокированы сканером секретов и какие категории PII будут замаскированы.

## Цель

Предоставить универсальный CLI-интерфейс управления Git-источниками (`ctx repo add`, `ctx repo list`, `ctx repo sync`) и детерминированный read-only режим `--dry-run` без какого-либо хардкода под конкретные проекты, сохранив полную обратную совместимость с `ctx agent repo sync|list|graph` и `ctx repo graph`.

## Область изменений

- **CLI (`cmd/ctx/`)**: выделить человеческую группу `RepoCmd` (`ctx repo add|list|sync|graph`), оставив `AgentRepoCmd` (`ctx agent repo sync|list|graph`) без ломающих изменений.
- **Клиент API (`internal/ctxclient/`)**: добавить типизированные методы `ListSources`, `UpsertSource`, `SyncSources` поверх существующих эндпоинтов `/api/v1/sources` и `/api/v1/sources/sync`.
- **Движок Git-источников (`internal/sources/git/`)**: добавить read-only функцию `DryRun(ctx, scanner, cfg)` с переиспользованием точной логики `git rev-parse`, `git ls-tree`, `allowlist`, `.ctxignore` и `security.Scanner`.
- **Безопасность (`internal/security/`)**: добавить чистый метод подсчета замаскированных PII по категориям (`RedactPIIWithStats`) без возврата или логирования исходных значений PII.

## Вне области изменений

- Изменение схемы PostgreSQL или добавление новых миграций.
- Изменение логики публикации в OpenViking или контрактов `ctx agent repo`.
- Поддержка источников Confluence Data Center в `ctx repo` (для них остается общий API `/api/v1/sources`).

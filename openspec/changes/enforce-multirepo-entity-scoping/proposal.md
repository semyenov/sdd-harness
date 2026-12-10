# Proposal: enforce-multirepo-entity-scoping

## Problem

В схеме PostgreSQL колонки `repo_name` уже присутствуют в таблицах `proposals` и `action_pages`, а для задач существует связующая таблица `task_repositories`. Однако на практике скоупинг сущностей по репозиториям не работает сквозным образом:

1. `sqlc`-запросы, `PGStore` и `MemoryStore` не записывают и не читают `repo_name` для `proposals` и `action_pages`; в БД колонка всегда остается пустой (`''`).
2. `TaskFilter`, `ActionPageFilter` и `ListProposals` не поддерживают фильтрацию по репозиторию на уровне хранилища (`RepoID` / `RepoName`), а REST-эндпоинты `GET /api/v1/tasks`, `GET /api/v1/proposals`, `GET /api/v1/pages` не принимают query-параметр `?repo=`.
3. Эндпоинты создания `POST /api/v1/tasks`, `POST /api/v1/proposals`, `POST /api/v1/pages` не принимают явную привязку к репозиторию (`repo_id` / `repo_ids`), не наследуют репозиторий автоматически из связанных `task_id`/`spec_id` и не проверяют конфликты репозиториев или существование `repo_id` в реестре `repositories`.
4. Существующие записи `proposals` и `action_pages` не заполнены значениями `repo_name` из связанных спецификаций и задач, а составные индексы `(repo_name, status, created_at DESC)` для частых выборок по репозиторию и статусу отсутствуют.

## Goal

Обеспечить сквозной, валидируемый и производительный multirepo-скоупинг для трех ключевых сущностей control-plane (`tasks`, `proposals`, `action_pages`) на уровнях БД, `store` (`PGStore` и `MemoryStore`) и Huma v2 REST API:

- Оживить `repo_name` в `proposals` и `action_pages` (модели, `sqlc`, `PGStore`, `MemoryStore`), выполнить idempotent backfill-миграцию из `specs` и `task_repositories`, добавить составные индексы `(repo_name, status, created_at DESC)`.
- Добавить `RepoID` в `TaskFilter`, `RepoName` в `ActionPageFilter` и ввести `ProposalFilter` с `Status` и `RepoName`; реализовать SQL-фильтрацию по `?repo=` в `GET /api/v1/tasks`, `GET /api/v1/proposals`, `GET /api/v1/pages`.
- Добавить прием, наследование и валидацию `repo_id` (и `repo_ids` для задач) в `POST /api/v1/tasks`, `POST /api/v1/proposals`, `POST /api/v1/pages` с возвратом `422 Unprocessable Entity` при неизвестном `repo_id` или конфликте репозиториев.
- Подтвердить паритет поведения `MemoryStore` и `PGStore` (PostgreSQL 17) автоматизированными тестами.

## Non-Goals

- Изменение контракта `GET /specs` и `contextpack` (уже покрыто `multirepo-scoping-isolation`).
- Принудительное требование `repo_id` для legacy-запросов без указания репозитория (обратная совместимость сохраняется: пустой `repo_name` допустим, если репозиторий не указан явно и не наследуется).
- Изменение Web UI шаблонов за пределами API/store-контрактов (при необходимости UI может использовать новый `?repo=` отдельно).

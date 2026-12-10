# Proposal: Изоляция мультирепозиторности в /specs, /architecture и contextpack (repo_name scoping)

## Контекст и проблема

CTX Hub поддерживает регистрацию и синхронизацию нескольких репозиториев через `openspec/architecture.yaml` (`ctx repo sync`) и хранит спецификации с привязкой к `repo_name` (`specs.repo_name`), а материалы OpenViking с привязкой к репозиторию в URI и provenance. Однако три ключевых потребителя данных пока не изолируют контекст по `repo_name`:

1. **Веб-страницы `/specs` и `/specs/{slug}` (`internal/api/specs_page.go`, `internal/api/views/specs.templ`, `internal/api/views/spec_detail.templ`)**:
   - `GET /specs` вызывает `deps.Repo.ListSpecs(ctx)`, который возвращает только спецификации с пустым `repo_name == ""`, из-за чего спецификации, синхронизированные для конкретных репозиториев (`repo_name != ""`), не видны в общем списке или не могут быть отфильтрованы по репозиторию.
   - Нет параметра `?repo=<repo_name>` и UI-фильтра по репозиторию на `/specs`.
   - `GET /specs/{slug}` не принимает `?repo=<repo_name>` и вызывает `GetSpecBySlug(ctx, slug)`, что приводит к коллизиям при одинаковых `slug` в разных репозиториях и невозможности открыть repo-scoped спецификацию.

2. **Веб-страница `/architecture` (`internal/api/architecture_page.go`, `internal/api/views/architecture.templ`)**:
   - Параметр `?repo=<repo_id>` используется только для выбора `focusRepo` на C2/C3-диаграммах, но не изолирует список карточек и не сохраняется во всех навигационных ссылках (`stack`, `drifted`, `view`, переход в `/specs`).
   - В интерфейсе нет явного переключателя репозитория и прямых ссылок из карточки репозитория в отфильтрованный список его спецификаций (`/specs?repo=<repo_id>`).

3. **Сборка контекстного пакета и гибридный поиск (`internal/contextpack/pack.go`, `internal/contextpack/search.go`, `cmd/ctx/core_cmd.go`, `internal/api/server.go`, `internal/mcp/server.go`)**:
   - `contextpack.Request` и `contextpack.SearchOptions` не имеют поля `repo_name`.
   - `contextpack.Assemble` загружает все активные материалы всех репозиториев без изоляции по `repo_name`, разрешает `SpecSlug` только через `GetSpecBySlug` (без учета `repo_name`), а `buildC4L1ArchitectureOverview` включает C1/C2/C3-описание всех зарегистрированных репозиториев, расходуя бюджет `MaxBytes` и подмешивая архитектуру несвязанных репозиториев.
   - CLI-команда `ctx pack` не принимает флаг `--repo`.

## Цель

Обеспечить сквозную, на 100% универсальную (без хардкода под конкретные проекты) изоляцию по `repo_name` в:
- Web UI `/specs` и `/specs/{slug}` (фильтрация по `?repo=`, отображение бейджа репозитория, разрешение коллизий `slug` по паре `(repo_name, slug)`);
- Web UI `/architecture` (скоупинг по `?repo=`, сохранение контекста репозитория в фильтрах и ссылках на `/specs?repo=`);
- `contextpack.Assemble`, `contextpack.HybridSearch`, HTTP API, MCP-инструментах и CLI `ctx pack --repo` (изоляция материалов, спецификаций и C4-обзора архитектуры по `repo_name` с сохранением обратной совместимости при пустом `repo_name`).

## Не входит в объем

- Изменение модели прав доступа (RBAC) или мультитенантности между разными организациями.
- Миграция существующих URI в OpenViking или изменение формата `openspec/architecture.yaml`.
- Изменение логики работы с git worktree вне передачи `repo_name` в `contextpack.Request`.

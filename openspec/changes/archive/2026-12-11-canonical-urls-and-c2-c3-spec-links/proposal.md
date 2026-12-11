---
wave: 1
owned_paths:
  - openspec/architecture.yaml
  - internal/api/canonical_urls.go
  - internal/api/canonical_urls_test.go
  - internal/api/server.go
  - internal/api/specs_page.go
  - internal/api/views/spec_detail.templ
  - internal/api/views/spec_detail_templ.go
  - internal/api/architecture_page.go
  - internal/api/architecture_svg.go
  - internal/api/views/architecture.templ
  - internal/api/views/architecture_templ.go
  - internal/api/repos_api.go
  - internal/contextpack/pack_arch_l1.go
---
# Proposal: Единые канонические URL и связность C2 -> C3 -> Specs

## Why

В мульти-репозиторном режиме CTX Hub выявлены два взаимосвязанных архитектурных разрыва, зафиксированных в утвержденных решениях команды `d09807e9` («Единые адреса CTX Hub на основе существующих имен проекта и репозитория») и `2fa3768c` («Открывать отправленную ссылку на спецификацию в исходном репозитории»):

1. **Неоднозначные и cookie-зависимые ссылки на сущности**: текущие адреса `/specs/{slug}` и `/tasks/{id}` опираются на query-параметр `?repo=` или браузерный cookie `ctx_repo`. Когда ревьюер копирует ссылку из одного репозитория/проекта, а коллега открывает ее при другом выбранном в браузере `ctx_repo` (или в чистой сессии после входа), либо когда два репозитория содержат спецификацию с одинаковым `slug`, ссылка либо открывает чужой документ, либо теряет контекст репозитория и ревизии.
2. **Разорванная навигация по цепочке C2 -> C3 -> Specs -> Consumers**:
   - В `openspec/architecture.yaml` у C3-компонентов не заполнены `container_id` и `specs[]`, а DTO `internal/api/architecture_svg.go`, `internal/api/architecture_page.go`, `internal/api/views/architecture.templ` и `internal/contextpack/pack_arch_l1.go` не пробрасывают эти поля.
   - В `POST /api/v1/repos/register` (`internal/api/repos_api.go`) все синхронизируемые спецификации сохраняются с жестко заданным `spec_kind="internal"`, игнорируя публичные контракты из `exposes[]` манифеста и C2-контейнеров.
   - На `/architecture` клик по C2-контейнеру не фильтрует C3-компоненты по контейнеру, ссылки на контракты и спецификации ведут на `/specs/{slug}` с потерей репозитория, а общие библиотеки без `container_id` не объясняют, какими контейнерами они используются.
   - На странице спецификации не отображаются явно привязанные C2-контейнеры, C3-компоненты, потребляющие репозитории (`repo_dependencies`) и поддержка адресного просмотра ревизии `/revisions/{rev}`.

## What Changes

1. **Единые канонические URL проекта и репозитория (`d09807e9`, `2fa3768c`)**:
   - Вводятся канонические SSR-маршруты на основе существующих имен проекта и репозитория без псевдонимов и дублирования владельца:
     - Проектные маршруты: `/<project>/tasks/<key>`, `/<project>/architecture`.
     - Репозиторные маршруты: `/<project>/<repo>/architecture`, `/<project>/<repo>/specs/<slug>`, `/<project>/<repo>/specs/<slug>/revisions/<rev>`.
   - Глобальные разделы и системные пути (`/inbox`, `/tasks`, `/proposals`, `/specs`, `/agents`, `/architecture`, `/adrs`, `/events`, `/timeline`, `/team`, `/pages`, `/reviews`, `/handoffs`, `/ui`, `/api`, `/mcp`, `/health`, `/schemas`, `/openapi`, `/docs`, `/assets`, `/static`, `/downloads`, `/install.sh`, `/login`, `/logout`, а также удаленные короткие префиксы `t`, `s`, `p`, `r`) защищаются таблицей зарезервированных корневых сегментов с проверкой коллизий.
   - Прямые канонические ссылки разрешают целевой объект строго по URL-пути после аутентификации и проверки ACL, не зависят от cookie `ctx_repo` и не изменяют пользовательские предпочтения списков (`ctx_repo`).
   - Старые адреса (`/specs/{slug}`, `/specs/{uuid}`, `/specs/{slug}?repo=...`, `/tasks/{id}`) при однозначном разрешении доступного объекта перенаправляют (`302 Found`) на канонический адрес; для глобальных спецификаций без репозитория (`/specs/{slug}`) сохраняется однозначный адрес; при неоднозначном `slug` (2+ доступных репозитория) рендерится SSR-страница выбора только среди доступных пользователю документов; при неизвестном или недоступном ID возвращается общий `404 Not Found` без раскрытия названия и репозитория.

2. **Фундамент связности C2 -> C3 -> Specs -> Consumers**:
   - В `openspec/architecture.yaml` заполняются `container_id` для компонентов одного контейнера (общие кросс-контейнерные библиотеки явно оставлены без `container_id` с комментарием) и `specs[]` со ссылками на канонические спецификации `openspec/specs/`.
   - Поля `container_id` и `specs[]` пробрасываются через `internal/api/architecture_svg.go`, `internal/api/architecture_page.go`, `internal/api/views/architecture.templ` и `internal/contextpack/pack_arch_l1.go`.
   - `POST /api/v1/repos/register` (`internal/api/repos_api.go`) определяет `spec_kind="contract"` для всех спецификаций, объявленных в `exposes[]` корня манифеста или любого C2-контейнера, и `"internal"` для остальных.
   - На `/architecture` (и `/<project>/<repo>/architecture`) клик по C2-контейнеру фильтрует C3-компоненты (`?view=c3&container=<id>#c3-components`), все ссылки на контракты и спецификации ведут на канонические URL без потери `repo`, а компоненты без `container_id` явно показывают пометку «принадлежность не объявлена» и список использующих C2-контейнеров.
   - На странице спецификации (`internal/api/specs_page.go`, `internal/api/views/spec_detail.templ`) отображаются репозиторий-владелец, каноническая ссылка для копирования, привязанные C2-контейнеры и C3-компоненты, потребляющие репозитории (`repo_dependencies`) и просмотр ревизии `/revisions/{rev}`.

## Boundaries & Constraints

- **Стек**: чистый Go 1.26+ (`go.mod`), `a-h/templ` SSR, Huma v2, строгий CSP без inline `style=""`, внешних `http://` ссылок и Node.js/Python/TypeScript.
- **Строгие границы файлов (owned_paths)**:
  - Изменяются исключительно файлы, перечисленные в `owned_paths` frontmatter выше, и соответствующие `*_test.go`.
  - **Запрещено изменять**: `internal/store/*`, `internal/service/*`, `internal/openspec/*`, `internal/api/tasks.go`, `internal/api/decision_actions.go`.
- **Безопасность и герметичность**:
  - Аутентификация выполняется строго ДО чтения данных из хранилища (исключая existence oracle).
  - При неизвестном или недоступном идентификаторе спецификации/задачи ответ не раскрывает название, `slug` или репозиторий.
  - Все пользовательские значения в SVG и HTML экранируются (`html.EscapeString`, `url.PathEscape`, `templ` auto-escaping).
  - Все тесты герметичны и не обращаются к `~/.ctx` или хостовым `.worktrees/`.
- **Граница OpenViking AGPL-3.0**: не затрагивается; записи в `viking://resources/` по-прежнему проходят только через governance-слой `ctx-serve`.

## Non-Goals

- Изменение схемы PostgreSQL 17, добавление таблицы исторических снимков ревизий спецификаций или изменение методов `internal/store/*` (просмотр `/revisions/{rev}` в Волне 1 обслуживает точную активную ревизию `rev == spec.Revision` и fail-closed возвращает `404` для недоступных ревизий).
- Перевод остальных разделов (`/proposals`, `/adrs`, `/pages`, `/reviews`, `/agents`, `/events`) и CLI/MCP вывода на проектные/репозиторные префиксы (Волна 1 покрывает задачи, архитектуру и спецификации с ревизиями, закладывая общие резолверы в `canonical_urls.go`).
- Изменение логики `internal/api/tasks.go` или `internal/api/decision_actions.go`.

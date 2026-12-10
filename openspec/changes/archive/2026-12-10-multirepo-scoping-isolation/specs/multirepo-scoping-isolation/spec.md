# Specification: Multi-Repo Scoping Isolation

## Purpose

Определяет требования к универсальной изоляции данных по `repo_name` на веб-страницах `/specs`, `/specs/{slug}`, `/architecture`, а также при сборке контекстного пакета (`contextpack.Assemble`), гибридном поиске (`contextpack.HybridSearch`) и в CLI/API/MCP-интерфейсах.

## ADDED Requirements

### Requirement: Изоляция и фильтрация спецификаций по репозиторию на /specs и /specs/{slug}
Веб-интерфейс `/specs` MUST поддерживать отображение спецификаций всех репозиториев и фильтрацию по query-параметру `repo`, а `/specs/{slug}` MUST разрешать спецификацию по паре `(repo_name, slug)` при наличии `repo`.

#### Scenario: Фильтрация списка спецификаций по ?repo=<repo_name>
- **GIVEN** в хранилище есть спецификации для репозиториев `service-a` и `service-b`
- **WHEN** авторизованный пользователь запрашивает `GET /specs?repo=service-a`
- **THEN** страница возвращает только спецификации с `repo_name == "service-a"`
- **AND** ссылки вкладок статусов (`all`, `approved`, `draft`, `superseded`) и форма поиска сохраняют параметр `repo=service-a`
- **AND** ссылка на каждую спецификацию содержит `?repo=service-a`

#### Scenario: Отображение всех спецификаций без фильтра repo
- **GIVEN** в хранилище есть спецификации для нескольких репозиториев и legacy-спецификации с пустым `repo_name`
- **WHEN** авторизованный пользователь запрашивает `GET /specs` без параметра `repo`
- **THEN** страница отображает спецификации всех репозиториев и элементы фильтрации по доступным репозиториям
- **AND** на карточках спецификаций с непустым `repo_name` отображается имя репозитория

#### Scenario: Разрешение коллизии одинаковых slug в разных репозиториях на /specs/{slug}
- **GIVEN** в хранилище есть спецификация `auth` в репозитории `service-a` и спецификация `auth` в репозитории `service-b` с разным содержимым
- **WHEN** авторизованный пользователь запрашивает `GET /specs/auth?repo=service-b`
- **THEN** страница отображает содержимое спецификации `auth` именно из репозитория `service-b`
- **AND** ссылка возврата к списку спецификаций ведет на `/specs?repo=service-b`

### Requirement: Скоупинг и навигация по репозиторию на /architecture
Веб-страница `/architecture` MUST поддерживать изоляцию и фокусировку представления по query-параметру `repo` с сохранением выбранного репозитория в навигационных ссылках.

#### Scenario: Скоупинг /architecture по ?repo=<repo_id>
- **GIVEN** в реестре зарегистрированы репозитории `service-a`, `service-b` (зависимость `service-a`) и несвязанный `service-c`
- **WHEN** авторизованный пользователь запрашивает `GET /architecture?repo=service-a`
- **THEN** фокус диаграммы и карточек устанавливается на `service-a`, а несвязанный `service-c` не смешивается с выбранным скоупом
- **AND** ссылки переключения уровней диаграммы (`c2`, `c3`, `landscape`) сохраняют параметр `repo=service-a`
- **AND** ссылка перехода к спецификациям ведет на `/specs?repo=service-a`

### Requirement: Изоляция материалов и спецификаций по repo_name в contextpack
`contextpack.Assemble` и `contextpack.HybridSearch` MUST поддерживать параметр `repo_name` и при его указании строго исключать материалы других репозиториев из результатов поиска, командных решений и 1-hop связей.

#### Scenario: Исключение материалов чужих репозиториев при сборке ContextPack
- **GIVEN** в хранилище есть активный материал репозитория `service-a` (`viking://resources/repos/service-a/docs/api.md`) и активный материал репозитория `service-b` (`viking://resources/repos/service-b/docs/api.md`), оба релевантные запросу `api`
- **WHEN** вызывается `contextpack.Assemble` с `Query: "api"` и `RepoName: "service-a"`
- **THEN** в `Response.Materials` попадает материал `service-a`
- **AND** материал `service-b` отсутствует в `Response.Materials`

#### Scenario: Разрешение repo-scoped спецификации в ContextPack
- **GIVEN** в хранилище есть спецификации со slug `billing` в `service-a` и `service-b`
- **WHEN** вызывается `contextpack.Assemble` с `SpecSlug: "billing"` и `RepoName: "service-b"`
- **THEN** поле `Response.Spec` содержит спецификацию `billing` из репозитория `service-b`

#### Scenario: Обратная совместимость при пустом repo_name
- **GIVEN** в хранилище есть активные материалы нескольких репозиториев
- **WHEN** вызывается `contextpack.Assemble` с пустым `RepoName: ""` и без `TaskID`
- **THEN** фильтрация по репозиторию не применяется и возвращаются релевантные материалы согласно стандартному ранжированию

### Requirement: Скоупинг C4-обзора архитектуры в contextpack по repo_name
Функция формирования `ArchitectureOverview` в `contextpack.Assemble` MUST ограничивать детальное C2/C3-описание указанным `repo_name`, не включая внутренности несвязанных репозиториев.

#### Scenario: C4-обзор включает детали только целевого репозитория и 1-hop зависимости
- **GIVEN** зарегистрированы репозитории `service-a` (зависит от `service-b`), `service-b` и несвязанный `service-c`, каждый с C2-контейнерами и C3-компонентами
- **WHEN** вызывается `contextpack.Assemble` с `RepoName: "service-a"`
- **THEN** `Response.ArchitectureOverview` содержит C2-контейнеры и C3-компоненты `service-a`
- **AND** `Response.ArchitectureOverview` содержит только краткую L1-связь на `service-b` без его C3-компонентов
- **AND** `Response.ArchitectureOverview` не упоминает несвязанный репозиторий `service-c`

### Requirement: Поддержка флага --repo в CLI ctx pack и параметрах API/MCP
CLI `ctx pack`, HTTP API (`/api/v1/context/pack`, `/api/v1/context/search`) и MCP-инструменты (`sdd_get_context_pack`, `sdd_search_context`) MUST принимать параметр репозитория и передавать его в `contextpack`.

#### Scenario: Передача --repo в CLI ctx pack
- **GIVEN** пользователь запускает `ctx pack "auth flow" --repo service-a`
- **WHEN** CLI формирует запрос к `BuildContextPack`
- **THEN** поле `RepoName` в `contextpack.Request` равно `"service-a"`

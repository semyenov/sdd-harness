# Delta Spec: c4-architecture-and-multirepo

## ADDED Requirements

### Requirement: Сквозная трассировка C1-C4 с разделением четырех типов свидетельств на ребрах
Система MUST предоставлять pure-Go трассировщик C1-C4 (`internal/openspec/c4_trace.go`), строящий детерминированный граф вертикальных переходов (C1 система -> C2 контейнер -> C3 компонент -> C4 файл, строка и Go-символ в конкретной Git-ревизии) и горизонтальных взаимодействий с глаголом и направлением. Каждое ребро графа MUST явно указывать источник, Git-ревизию и строго один из четырех типов свидетельства (`EdgeEvidenceKind`): `manifest_declaration` (декларация в `openspec/architecture.yaml@<rev>`), `allowed_import` (разрешенный импорт C3 -> C3 из `allowed_imports`, помеченный отдельно как статическое разрешение, не доказывающее вызов при конкретном запросе), `code_symbol` (факт из Go AST через `go/parser` + `go/ast` поверх `git show <rev>:<path>` или рабочей копии с точными `file`, `line`, `symbol` и `git_rev`) и `di_wiring` (явная привязка реализации интерфейса в точке сборки при запуске). Для первого выпуска трассировщик SHALL ограничиваться режимом чтения одного Go-сценария (`stack: go`), не добавляя многоязыковый граф вызовов и отдельный блокирующий C4-гейт.

#### Scenario: Сквозной путь для GET /specs/{slug} от C1 до handleGetSpecHTML в выбранной Git-ревизии
- **GIVEN** Go-репозиторий `semyenov/sdd-harness` с валидным `openspec/architecture.yaml` (`c1.system: CTX`, контейнер `ctx-hub`, компонент `api`) и коммитом `<rev>`, в котором маршрут `GET /specs/{slug}` зарегистрирован и вызывает `handleGetSpecHTML` в `internal/api/specs_page.go`
- **WHEN** система выполняет трассировку C1-C4 для маршрута `GET /specs/{slug}` в ревизии `<rev>`
- **THEN** результат содержит статус `ok`, канонический SHA коммита `<rev>` и вертикально-горизонтальный путь `CTX (C1)` -> `ctx-hub (C2)` -> `api (C3)` -> `handleGetSpecHTML` с точным `file:line@<rev>`
- **AND** каждое ребро пути имеет непустой глагол, направление и корректный тип свидетельства (`manifest_declaration` или `code_symbol`)

#### Scenario: Разделение трех свидетельств вызова GetSpecByRepoSlug и отдельной подписи allowed_import
- **GIVEN** Go-репозиторий в ревизии `<rev>`, где `handleGetSpecHTML` вызывает `deps.Repo.GetSpecByRepoSlug`, интерфейс `store.SpecProposalStore` (в составе `store.Repository`) объявляет `GetSpecByRepoSlug`, `cmd/ctx-serve/main.go` инициализирует `pgStore := store.NewPGStore(...)` и передает `Repo: pgStore` в `api.Dependencies`, метод `(*PGStore).GetSpecByRepoSlug` реализован в `internal/store/multirepo_postgres.go`, а компонент `api` имеет `allowed_imports: [store]`
- **WHEN** система выполняет трассировку C1-C4 для `GET /specs/{slug}` или символа `handleGetSpecHTML` в ревизии `<rev>`
- **THEN** от вызова `GetSpecByRepoSlug` формируются три раздельных свидетельства: (1) `code_symbol` на метод интерфейса `GetSpecByRepoSlug` в `internal/store/interface.go:<line>@<rev>`, (2) `di_wiring` на привязку `pgStore` к `api.Dependencies.Repo` в `cmd/ctx-serve/main.go:<line>@<rev>` и (3) `code_symbol` на реализацию `(*PGStore).GetSpecByRepoSlug` в `internal/store/multirepo_postgres.go:<line>@<rev>`
- **AND** связь `api -> store` из `openspec/architecture.yaml@<rev>` выводится отдельным ребром с типом `allowed_import` и явной подписью, отделяющей ее от доказательства вызова

#### Scenario: Ограничение первого выпуска стеком Go без блокирующего C4-гейта
- **GIVEN** репозиторий с `openspec/architecture.yaml` со `stack: python`
- **WHEN** система вызывает трассировщик C1-C4 для этого репозитория
- **THEN** трассировщик возвращает структурированную диагностику `non_go_stack_unsupported` без домысливания узлов C4
- **AND** существующая проверка `openspec.CheckArchitecture` не добавляет блокирующего C4-гейта трассировки

### Requirement: Обратный переход из кода C4 к компоненту C3, контейнеру C2 и репозиторию
Система MUST предоставлять функцию обратного резолва (`ReverseResolveC4`), которая по координате исходного кода (`file` с опциональным `line`) или имени Go-символа (`symbol`) в заданной Git-ревизии возвращает канонический `repo_id`, узел C4 (`file`, `line`, `symbol`), владеющий C3-компонент, статус объявления принадлежности к C2-контейнеру, контекст C1 и список связанных спецификаций `C3Component.Specs`.

#### Scenario: Обратный переход от handleGetSpecHTML и PGStore.GetSpecByRepoSlug
- **GIVEN** Go-репозиторий `semyenov/sdd-harness` в ревизии `<rev>` с компонентами `api` (`internal/api`) и `store` (`internal/store`)
- **WHEN** система выполняет обратный резолв для символа `handleGetSpecHTML` (или `internal/api/specs_page.go:<line>`) и отдельно для `PGStore.GetSpecByRepoSlug` (или `internal/store/multirepo_postgres.go:<line>`) в ревизии `<rev>`
- **THEN** для `handleGetSpecHTML` возвращаются `repo_id: "semyenov/sdd-harness"`, C3-компонент `api`, точные координаты символа в `<rev>` и его `specs[]`
- **AND** для `PGStore.GetSpecByRepoSlug` возвращаются `repo_id: "semyenov/sdd-harness"`, C3-компонент `store`, точные координаты метода в `<rev>` и его `specs[]`

### Requirement: Явное отражение незаданного container_id, общих библиотек и честная диагностика пробелов
Если у C3-компонента в `openspec/architecture.yaml` поле `container_id` не задано, трассировщик MUST устанавливать `ownership_declared: false` с явной пометкой об отсутствии объявленной принадлежности (`принадлежность не объявлена`) и перечислять использующие его C2-контейнеры в `used_by_containers` с указанием основания связи (импорт из точки входа контейнера или декларация), не подменяя использование единоличным владением. При недоступной Git-ревизии, отсутствующем маршруте/символе или некорректном имени ссылки/пути трассировщик MUST возвращать структурированную диагностику (`git_rev_unavailable`, `route_not_found`, `symbol_not_found`, `file_not_found`, `di_wiring_not_found`) и не фабриковать вымышленные ребра.

#### Scenario: Общая библиотека без container_id показывает отсутствие объявленной принадлежности и список использующих контейнеров
- **GIVEN** Go-репозиторий, где контейнеры `ctx-hub` (`cmd/ctx-serve`) и `ctx` (`cmd/ctx`) оба импортируют общий C3-компонент `store` без заданного `container_id`
- **WHEN** система выполняет трассировку или обратный резолв для компонента `store`
- **THEN** у узла `store` установлено `ownership_declared: false` и диагностическое пояснение об отсутствии объявленной принадлежности
- **AND** `used_by_containers` содержит оба контейнера `ctx` и `ctx-hub` с указанием основания каждой связи по коду

#### Scenario: Недоступная Git-ревизия и отсутствующий символ возвращают честную диагностику без домыслов
- **GIVEN** Go-репозиторий с валидным `openspec/architecture.yaml`
- **WHEN** система запрашивает трассировку для несуществующей Git-ревизии `deadbeef0000` или для отсутствующего маршрута `GET /nonexistent`
- **THEN** для несуществующей ревизии возвращается статус `rev_unavailable` с диагностикой `git_rev_unavailable` и пустым списком ребер C4
- **AND** для отсутствующего маршрута возвращается статус `not_found` с диагностикой `route_not_found` без подмены синтетическим обработчиком

#### Scenario: Небезопасная Git-ссылка или обход каталогов отклоняются fail-closed
- **GIVEN** запрос трассировки с `rev: "--exec=id"` или обратный резолв с `file: "../etc/passwd"`
- **WHEN** трассировщик валидирует входные параметры до вызова нативного `git`
- **THEN** запрос отклоняется с ошибкой валидации без запуска внешних процессов и без чтения файлов за пределами корня репозитория

### Requirement: Точная проверка дрейфа спецификаций по привязке C3Component.Packages к C3Component.Specs
Функция `DetectSpecDriftWithManifest` в `internal/openspec/spec_drift.go` MUST сопоставлять измененные production-файлы (под `cmd/` и `internal/`, исключая `*_test.go`) с компонентами C3 из `ArchitectureManifest` по `C3Component.Packages`. Если у затронутого компонента C3 задан непустой список `Specs`, изменение production-кода SHALL считаться покрытым только при наличии сопутствующего изменения хотя бы одной из указанных спецификаций (`openspec/specs/<slug>/...` или `openspec/changes/<change>/specs/<slug>/spec.md`); изменение посторонней спецификации MUST оставлять файл в `OrphanCodeFiles` и фиксировать `ComponentDrift`. При пустом `Specs` у компонента или отсутствии манифеста система MUST сохранять обратную совместимость с существующим поведением `DetectSpecDrift`.

#### Scenario: Изменение посторонней спецификации не закрывает дрейф C3-компонента с заданными specs
- **GIVEN** `ArchitectureManifest`, где компонент `api` покрывает `internal/api` и привязан к `specs: ["c4-architecture-and-multirepo"]`, и список измененных файлов `["internal/api/routes_c4_trace.go", "openspec/specs/action-pages/spec.md"]`
- **WHEN** вызывается `DetectSpecDriftWithManifest`
- **THEN** отчет возвращает `Status: "orphan_changes"`, включает `internal/api/routes_c4_trace.go` в `OrphanCodeFiles` и указывает ожидаемый slug `c4-architecture-and-multirepo` в `ComponentDrift`

#### Scenario: Изменение связанной спецификации закрывает дрейф, а пустой specs сохраняет обратную совместимость
- **GIVEN** `ArchitectureManifest`, где компонент `api` имеет `specs: ["c4-architecture-and-multirepo"]`, а компонент `openspec` имеет пустой `specs: []`
- **WHEN** вызывается `DetectSpecDriftWithManifest` с `["internal/api/routes_c4_trace.go", "openspec/changes/demo/specs/c4-architecture-and-multirepo/spec.md"]` и отдельно с `["internal/openspec/c4_trace.go", "openspec/specs/action-pages/spec.md"]`
- **THEN** оба вызова возвращают `Status: "clean"` и пустой список `OrphanCodeFiles`

### Requirement: HTTP API трассировки C1-C4, обратного перехода и HTMX-фрагмента
Сервер `ctx-serve` MUST предоставлять аутентифицированные Huma v2 read-only эндпоинты `GET /api/v1/architecture/trace` (параметры `repo`, `route`, `symbol`, `rev`), `GET /api/v1/architecture/reverse` (параметры `repo`, `file`, `line`, `symbol`, `rev`) и `GET /api/v1/architecture/trace/fragment` (pure-Go HTMX HTML-фрагмент с `Content-Type: text/html; charset=utf-8`, `Cache-Control: no-store`, строгим экранированием `html.EscapeString` и без inline-атрибутов `style=""`). Запросы без валидных учетных данных MUST отклоняться со статусом `401 Unauthorized`, запросы без целевого параметра или с небезопасными `rev`/`file` MUST отклоняться со статусом `422 Unprocessable Entity`, а при недоступной ревизии или отсутствующем символе эндпоинты MUST возвращать структурированную диагностику без фабрикации связей.

#### Scenario: Авторизованные запросы GET /api/v1/architecture/trace, /reverse и /trace/fragment возвращают узлы, основания и безопасный HTML
- **GIVEN** запущенный Huma-роутер `ctx-serve` с зарегистрированным локальным Git-источником Go-репозитория и авторизованным актором (включая роль `viewer`)
- **WHEN** клиент отправляет `GET /api/v1/architecture/trace?repo=<id>&route=GET+/specs/{slug}&rev=HEAD`, `GET /api/v1/architecture/reverse?repo=<id>&symbol=handleGetSpecHTML&rev=HEAD` и `GET /api/v1/architecture/trace/fragment?repo=<id>&route=GET+/specs/{slug}&rev=HEAD`
- **THEN** `/trace` возвращает `200 OK` с узлами C1-C4 и типизированными ребрами с 4 видами `EdgeEvidenceKind`, `/reverse` возвращает `200 OK` с C3-компонентом и `repo_id`, а `/trace/fragment` возвращает `200 OK` с `Content-Type: text/html; charset=utf-8`, `Cache-Control: no-store`, экранированным HTML и без `style=`

#### Scenario: Неавторизованные и некорректные запросы к API трассировки отклоняются
- **GIVEN** запущенный Huma-роутер `ctx-serve`
- **WHEN** неавторизованный клиент запрашивает `GET /api/v1/architecture/trace?route=GET+/specs/{slug}`, а авторизованный клиент запрашивает `GET /api/v1/architecture/trace` без `route` и `symbol` или `GET /api/v1/architecture/reverse?file=../secret.go`
- **THEN** неавторизованный запрос получает `401 Unauthorized`, а некорректные запросы получают `422 Unprocessable Entity`

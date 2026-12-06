# Capability: task-context-assembly

## Requirements

### Requirement: API и MCP-инструмент гибридной сборки Task Context Pack
`control-plane` SHALL предоставлять `POST /api/v1/context/pack` и MCP-инструмент `sdd_get_context_pack`, которые собирают дедуплицированный, ограниченный по бюджету байтов набор активных материалов зон `confirmed` и `team`, объединяя закрепленные URI, активные командные решения, поиск Postgres FTS / по точному ID и семантический поиск OpenViking в режиме best-effort.

#### Scenario: Гибридный пакет контекста объединяет командные решения, Postgres FTS и семантические совпадения OpenViking
- **GIVEN** в `control-plane` существуют активные материалы `confirmed` и утвержденное решение `team`, а OpenViking возвращает семантическое совпадение
- **WHEN** аутентифицированный актор вызывает `POST /api/v1/context/pack` с запросом и бюджетом `max_bytes`
- **THEN** `control-plane` возвращает HTTP `200 OK` с дедуплицированными материалами, упорядоченными по приоритету (закрепленные, командные решения, гибридный поиск), суммарный размер которых соблюдает `max_bytes`

#### Scenario: Пакет контекста корректно деградирует при недоступности семантического поиска OpenViking
- **GIVEN** семантический поиск OpenViking возвращает ошибку или не настроен
- **WHEN** аутентифицированный актор вызывает `POST /api/v1/context/pack`
- **THEN** `control-plane` возвращает HTTP `200 OK` с материалами из Postgres FTS и командных решений и устанавливает `semantic_used = false`

### Requirement: Локальная автонастройка MCP в worktree для SDD-агентов
`ctxclient.BuildAgentCommand` SHALL генерировать исключенные из Git конфигурации MCP, указывающие на `control-plane` (`/mcp`) и `OpenViking` (`/mcp`), наряду с конфигурациями хуков для `agy`, `codex` и `pigo` без загрязнения `git status`.

#### Scenario: Запуск agy, codex или pigo настраивает хуки и MCP с исключением из git
- **GIVEN** чистый git worktree и `CONTROL_PLANE_URL`
- **WHEN** `ctxclient.BuildAgentCommand` подготавливает `agy`, `codex` или `pigo`
- **THEN** соответствующий файл конфигурации MCP записывается в `.agents/mcp_config.json`, `.codex/config.toml` или `.pi-go/config.json`, регистрируется в `.git/info/exclude`, и `git status --porcelain` остается пустым

### Requirement: Автоматическая материализация Task Context Pack в worktree
`ctxclient.PrepareWorktree` и `ctxclient.SyncWorktreeContext` SHALL запрашивать Task Context Pack из `control-plane`, когда он доступен, и материализовать его в `.context/{brief.md,spec.md,materials/}` с автоматическим шардированием по заголовкам H2 для крупных документов.

#### Scenario: SyncWorktreeContext наполняет .context/materials/ из пакета контекста control-plane
- **GIVEN** worktree с `.context/session.json` и доступный `control-plane`, содержащий релевантные материалы
- **WHEN** выполняется `SyncWorktreeContext`
- **THEN** `.context/materials/` наполняется очищенными Markdown-файлами, на которые есть ссылки в `.context/brief.md`, при сохранении чистого `git status`

### Requirement: Расширенная сводка SessionStart и оперативные подсказки по тикетам на BeforeTurn
Движок `harnessd` SHALL внедрять ограниченную по размеру ориентировочную сводку на `SessionStart` (фаза, закрепленная спецификация, открытые пункты `tasks.md`, индекс `.context/materials/` и подсказки по MCP) и выполнять ограниченный по времени (<= 150 ms) поиск контекста по ID тикета на `BeforeTurn`, когда в промпте упоминается идентификатор тикета или ADR.

#### Scenario: SessionStart отображает открытые пункты tasks.md и индекс материализованного контекста
- **GIVEN** worktree, содержащий активный OpenSpec-файл `tasks.md` с невыполненными пунктами и материализованные файлы в `.context/materials/`
- **WHEN** срабатывает `SessionStart`
- **THEN** `harnessd` возвращает `InjectContext`, содержащий активную фазу, строки невыполненных задач, имена материализованных файлов и инструкции по MCP в пределах бюджета размера

#### Scenario: BeforeTurn внедряет краткие подсказки контекста для ID тикетов в промпте
- **GIVEN** `harnessd` настроен с обратным вызовом поиска контекста, возвращающим совпадающие материалы для `RISKINT-168`
- **WHEN** `BeforeTurn` получает промпт с упоминанием `RISKINT-168`
- **THEN** `harnessd` внедряет краткие заголовки совпадений и URI `viking://` в `InjectContext` без блокировки хода

# Возможность: task-context-assembly

## ADDED Requirements

### Requirement: Автоматическая синхронизация материалов контекста в harnessd без потери данных при сбое
При обработке SSE-событий `spec.updated` и `context.updated`, а также на `SessionStart` при пустом или отсутствующем `.context/materials/`, `harnessd` SHALL выполнять ограниченную по времени (<= 2s) синхронизацию пакета материалов через `POST /api/v1/context-pack` и материализовать полученные материалы в `.context/materials/` и `.context/brief.md`. Если `control-plane` недоступен или вернул пустой набор материалов, `harnessd` MUST сохранять существующие `.context/materials/` (`PreserveMaterials=true`) вместо их удаления.

#### Scenario: SSE context.updated обновляет материалы из control-plane
- **GIVEN** `harnessd` имеет активную сессию worktree и подключенный `control-plane`, возвращающий обновленные материалы из `POST /api/v1/context-pack`
- **WHEN** `ApplyEventEffectsDurably` обрабатывает событие `context.updated`
- **THEN** `harnessd` материализует обновленные файлы в `.context/materials/` и отражает их в `.context/brief.md`

#### Scenario: SSE context.updated при недоступном control-plane сохраняет существующие материалы
- **GIVEN** в worktree уже материализован файл `.context/materials/01-runbook.md`, а `control-plane` временно недоступен для `POST /api/v1/context-pack`
- **WHEN** `ApplyEventEffectsDurably` обрабатывает событие `context.updated`
- **THEN** `.context/materials/01-runbook.md` остается на диске и сохраняется в индексе `.context/brief.md`

#### Scenario: SessionStart автоматически материализует материалы при пустом .context/materials/
- **GIVEN** worktree запускает сессию `SessionStart` с пустым каталогом `.context/materials/`, а callback `OnFetchContextPack` возвращает релевантные материалы
- **WHEN** `harnessd` обрабатывает `SessionStart`
- **THEN** `harnessd` материализует `.context/materials/` и `.context/brief.md` до возврата стартового `InjectContext`

# Возможность: task-context-assembly

## MODIFIED Requirements

### Requirement: Автоматическая синхронизация материалов контекста в harnessd без потери данных при сбое
При обработке SSE-событий `spec.updated` и `context.updated`, а также на `SessionStart` и первом полном `BeforeTurn` при пустом или отсутствующем `.context/materials/`, `harnessd` SHALL выполнять ограниченную по времени (<= 5s) синхронизацию пакета материалов через канонический маршрут `POST /api/v1/context/pack` (используя имя репозитория как резервный запрос при отсутствии активного изменения) и материализовать полученные материалы в `.context/materials/` и `.context/brief.md` с корректными UTF-8 именами файлов. Если `control-plane` недоступен или вернул пустой набор материалов, `harnessd` MUST сохранять существующие `.context/materials/` (`PreserveMaterials=true`) вместо их удаления.

#### Scenario: harnessd запрашивает материалы по каноническому маршруту /api/v1/context/pack на первом BeforeTurn
- **GIVEN** worktree с пустым `.context/materials/` и без предшествующего `SessionStart`, а `control-plane` отвечает на `POST /api/v1/context/pack`
- **WHEN** `harnessd` обрабатывает первый `BeforeTurn`
- **THEN** `harnessd` запрашивает `POST /api/v1/context/pack`, материализует материалы в `.context/materials/` и `.context/brief.md` и отражает их в `InjectContext`

#### Scenario: SSE context.updated при недоступном control-plane сохраняет существующие материалы
- **GIVEN** в worktree уже материализован файл `.context/materials/01-runbook.md`, а `control-plane` временно недоступен для `POST /api/v1/context/pack`
- **WHEN** `ApplyEventEffectsDurably` обрабатывает событие `context.updated`
- **THEN** `.context/materials/01-runbook.md` остается на диске и сохраняется в индексе `.context/brief.md`

# Возможность: task-context-assembly

## MODIFIED Requirements

### Requirement: Расширенная сводка SessionStart и оперативные подсказки по тикетам на BeforeTurn
Движок `harnessd` SHALL внедрять ограниченную по размеру (`<= 1800` байт) ориентировочную сводку на `SessionStart` и первом полном `BeforeTurn` (фаза, закрепленная спецификация, связанные worktree, открытые пункты `tasks.md`, индекс `.context/materials/`, активный `Skill step` и подсказки единого CLI `ctx`) и выполнять ограниченный по времени (`<= 150 ms`) поиск контекста по ID тикета на `BeforeTurn`, когда в промпте упоминается идентификатор тикета или ADR.

#### Scenario: SessionStart отображает открытые пункты tasks.md, материалы и единый интерфейс ctx
- **GIVEN** worktree, содержащий активный OpenSpec-файл `tasks.md` с невыполненными пунктами и материализованные файлы в `.context/materials/`
- **WHEN** срабатывает `SessionStart`
- **THEN** `harnessd` возвращает `InjectContext` (`<= 1800` байт), содержащий активную фазу, строки невыполненных задач, имена материализованных файлов и подсказку команд единого CLI `ctx`

#### Scenario: BeforeTurn внедряет краткие подсказки контекста для ID тикетов в промпте
- **GIVEN** `harnessd` настроен с обратным вызовом поиска контекста, возвращающим совпадающие материалы для `RISKINT-168`
- **WHEN** `BeforeTurn` получает промпт с упоминанием `RISKINT-168`
- **THEN** `harnessd` внедряет краткие заголовки совпадений и URI `viking://` в `InjectContext` без блокировки хода
# Capability: task-context-assembly

## ADDED Requirements

### Requirement: Сборка Task Context Pack по идентификатору командной задачи (`task_id`)
`POST /api/v1/context/pack` и `contextpack.Assemble` SHALL поддерживать необязательный параметр `task_id` (UUID задачи из таблицы `tasks`). Когда `task_id` указан, сборщик MUST автоматически включать активные материалы, закрепленные за этой задачей в `task_material_pins`, а также её `pinned_uris`, подставлять привязанную спецификацию задачи (`spec_id` -> `spec_slug`) при отсутствии явного `spec_slug` и использовать `ticket_key`/`title` задачи как резервный поисковый запрос при пустом `query`, соблюдая заданный бюджет `max_bytes` и полную обратную совместимость для запросов без `task_id`.

#### Scenario: Контекст-пак по task_id приоритетно включает пины задачи и связанную спецификацию
- **GIVEN** существует задача `T1` со связанной спецификацией `auth`, записью в `task_material_pins` для материала `M1` и `pinned_uris = ["viking://resources/git/docs/guide.md"]`
- **WHEN** аутентифицированный актор вызывает `POST /api/v1/context/pack` с `{"task_id": "T1", "max_bytes": 60000}`
- **THEN** `control-plane` возвращает HTTP `200 OK`, включает `M1` и `viking://resources/git/docs/guide.md` в начале списка с причиной `"pinned"`, учитывает спецификацию `auth` и соблюдает ограничение суммарного размера `<= 60000` байт

#### Scenario: Несуществующий task_id возвращает 404 Not Found, а запрос без task_id работает по-прежнему
- **GIVEN** `control-plane` содержит активные материалы
- **WHEN** актор вызывает `POST /api/v1/context/pack` с несуществующим UUID `task_id`, а затем вызывает `POST /api/v1/context/pack` без `task_id` с `query = "auth"`
- **THEN** первый запрос возвращает HTTP `404 Not Found`, а второй возвращает HTTP `200 OK` с прежним поведением гибридной сборки

# Capability: task-context-assembly

## ADDED Requirements

### Requirement: Командный цикл через навык в чате агента
В чате поддерживаемого агента с навыком sdd-harness участник SHALL вести задачу естественным языком от постановки до приемки. Навык SHALL выполнять разрешенные операции через ctx agent и восстанавливать командное состояние через harness без ручных команд. Для решения человека допускается переход по ссылке из чата на командный портал.

#### Scenario: Решение по ссылке из чата
- **GIVEN** авторизованному принимающему агент показывает ссылку на конкретную задачу и снимок решения
- **WHEN** принимающий открывает ссылку, сверяет версию и явно подтверждает действие на портале с проверкой личности
- **THEN** реестр сохраняет решение для показанного снимка, и оба чата при чтении видят результат. Открытие ссылки, ее пересылка, запрос агента или подтверждение замененного снимка не утверждают версию.

#### Scenario: Два независимых чата
- **GIVEN** два авторизованных участника проекта открыли независимые чаты своих агентов с общим навыком и подключенным harness
- **WHEN** первый называет тикет, просит собрать материалы, подготовить спецификацию и поручить результат второму, затем второй спрашивает о своем поручении, предоставляет результат, а первый запрашивает приемку
- **THEN** после нужных подтверждений первый видит результат, критерий и решение, второй видит ту же версию требований и только доступные ему материалы. Передача истории чатов, ручной ввод команд и поиск рабочего дерева не требуются.

#### Scenario: Подтверждение принадлежит человеку
- **GIVEN** в чате показано ожидающее утверждение с точной версией, объектом и последствием
- **WHEN** модель генерирует согласие, участник отменяет действие, не имеет права или подтверждает устаревшую версию
- **THEN** утверждение не применяется. Только действие уполномоченного человека для показанного актуального снимка подтверждает этот объект; связанный ADR не меняет статус. При отсутствии проверяемого пользовательского подтверждения операция остается в ожидании; агент объясняет это прямо в чате.

#### Scenario: Неполные сведения
- **GIVEN** материалы подобраны по сходству либо связь с общей записью недоступна
- **WHEN** участник просит сообщить статус или записать поручение
- **THEN** агент отделяет предполагаемую связь от подтвержденной и не заявляет об успешной записи без подтверждения реестра.

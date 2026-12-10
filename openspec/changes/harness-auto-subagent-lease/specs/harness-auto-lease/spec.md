# Specification: Harness Auto Subagent Lease, Page Wait Hint, and Audit Spool 403 Fix

## ADDED Requirements

### Requirement: Асинхронная авто-регистрация и продление agent_lease в ctx hook через ctx daemon
При обработке событий хуков `SessionStart`, `PreToolUse` и `Stop` обработчик `ctx hook` / `harness.Engine` MUST асинхронно инициировать регистрацию, продление и освобождение `agent_lease` в CTX Hub через фоновый воркер `ctx daemon` без хардкода URL, токенов, путей или идентификаторов актора.

#### Scenario: Авто-регистрация agent_lease при SessionStart
- **GIVEN** запущен `ctx daemon` с настроенным адресом CTX Hub и токеном, а агент стартует сессию в git worktree
- **WHEN** в `ctx hook` поступает событие `SessionStart`
- **THEN** `ctx daemon` асинхронно отправляет запрос регистрации/upsert `agent_lease` с динамически вычисленными `worktree_key`, `actor_id`, `agent_kind`, `session_id`, `task_id` и `phase`
- **AND** ответ хука `SessionStart` возвращается без ожидания сетевого ответа CTX Hub

#### Scenario: Троттлированное продление agent_lease при PreToolUse
- **GIVEN** для пары `(worktree_key, session_id)` уже зарегистрирован активный `agent_lease`
- **WHEN** в `ctx hook` поступает серия событий `PreToolUse` в течение одного рабочего хода
- **THEN** `ctx daemon` обновляет `activity_summary` и отправляет heartbeat-продление `agent_lease` асинхронно с коалесингом и соблюдением минимального интервала продления
- **AND** высокочастотные вызовы `PreToolUse` не создают шторм сетевых запросов к CTX Hub

#### Scenario: Освобождение agent_lease при Stop
- **GIVEN** у сессии есть активный `agent_lease` в CTX Hub
- **WHEN** в `ctx hook` поступает событие `Stop`
- **THEN** `ctx daemon` асинхронно ставит в очередь освобождение (или перевод в `idle`) соответствующего `agent_lease`

### Requirement: Сохранение fast-path бюджета ctx hook менее 25 мс
Асинхронное управление `agent_lease` MUST NOT нарушать fast-path бюджет `ctx hook` (`<25 ms`) даже при медленном или недоступном CTX Hub.

#### Scenario: Быстрый ответ ctx hook при недоступном или медленном CTX Hub
- **GIVEN** сервер CTX Hub отвечает с задержкой 2 секунды или недоступен
- **WHEN** в `ctx hook` поступают события `SessionStart`, `PreToolUse` или `Stop`
- **THEN** `harness.Engine.Handle` ставит обновление lease в неблокирующую очередь и завершает обработку хука менее чем за 25 мс
- **AND** ошибка доставки lease в CTX Hub не приводит к падению или блокировке хука

### Requirement: Механическая подсказка ctx agent page wait после создания Action Page или Checkpoint
После успешного выполнения `ctx agent page create` или `ctx agent checkpoint create` (без флага `--wait`) система MUST механически выдавать подсказку `ctx agent page wait --id <uuid> --timeout 2h` с UUID созданной страницы в `PostToolUse` (и/или в текстовом выводе CLI).

#### Scenario: Подсказка в текстовом выводе CLI после ctx agent page create и checkpoint create
- **GIVEN** агент выполняет `ctx agent page create` или `ctx agent checkpoint create` без флага `--wait` и без `--json`
- **WHEN** CTX Hub успешно создает страницу с идентификатором `<uuid>`
- **THEN** вывод команды содержит подсказку `ctx agent page wait --id <uuid> --timeout 2h`

#### Scenario: Инъекция подсказки в PostToolUse после создания страницы
- **GIVEN** агент вызывает через shell-инструмент команду `ctx agent page create` или `ctx agent checkpoint create` без `--wait`
- **WHEN** в `harness.Engine` поступает событие `PostToolUse` с выводом, содержащим UUID созданной страницы `<uuid>`
- **THEN** `PostToolUse` добавляет в `InjectContext` подсказку `ctx agent page wait --id <uuid> --timeout 2h`

#### Scenario: Отсутствие лишней подсказки при --wait, ошибке или --json
- **GIVEN** агент вызывает `ctx agent checkpoint create --wait` или `ctx agent page create --json`, либо команда завершается с ошибкой
- **WHEN** завершается команда CLI или обрабатывается `PostToolUse`
- **THEN** формат `--json` остается валидным JSON без постороннего текста
- **AND** при `--wait` или ошибке подсказка `ctx agent page wait` не добавляется

### Requirement: Диагностика и исправление HTTP 403 при audit.v1 spool flush в ctx daemon
`ctx daemon` и `AuditSpool.FlushOnce` MUST корректно аутентифицировать и отправлять пакеты `audit.v1` в `POST /api/v1/audit/batches`, не допуская ложных `HTTP 403`, а при реальном отказе `HTTP 403` MUST возвращать и логировать структурированную диагностическую причину без утечки токенов, PII или сырых payload.

#### Scenario: Успешный spool flush audit.v1 с корректной аутентификацией и подтверждением
- **GIVEN** в локальном буфере `AuditSpool` накоплены записи аудита, а `ctx daemon` настроен на реальный endpoint `POST /api/v1/audit/batches` с валидным токеном участника/агента
- **WHEN** выполняется `AuditSpool.FlushOnce`
- **THEN** сервер принимает пакет с `HTTP 200` и возвращает точное подтверждение `audit.v1`
- **AND** подтвержденные файлы удаляются из локального буфера

#### Scenario: Структурированная диагностика при HTTP 403 без утечки секретов
- **GIVEN** сервер `POST /api/v1/audit/batches` отклоняет пакет с `HTTP 403` (например, роль `viewer`, чужой `actor_id` для `producer_id` или отозванный producer)
- **WHEN** выполняется `AuditSpool.FlushOnce` в `ctx daemon`
- **THEN** возвращаемая ошибка и лог содержат HTTP-статус `403`, санитизированную причину отказа из ответа сервера и `producer_id`
- **AND** неподтвержденные файлы сохраняются в буфере, а bearer-токен и сырые payload не попадают в логи

### Requirement: Герметичность тестов и интеграционная проверка audit.v1
Все автоматизированные тесты для авто-lease, подсказки `page wait` и интеграционный тест `audit.v1` spool flush MUST быть герметичными (`t.TempDir()`, `CTX_HOME`/`HOME`, локальный `httptest.NewServer`) и не обращаться к хостовым `~/.ctx` и `.worktrees/`.

#### Scenario: Герметичный запуск набора тестов
- **GIVEN** запускаются unit- и интеграционные тесты `internal/harness` и `cmd/ctx`
- **WHEN** выполняются тесты `go test -race`
- **THEN** все тесты проходят в изолированных временных каталогах без модификации хостового состояния

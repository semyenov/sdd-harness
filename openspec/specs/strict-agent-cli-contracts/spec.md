# Спецификация: Строгие контракты CLI ctx agent

## Requirements

### Requirement: Обязательный флаг --why для ctx agent start

Команда `ctx agent start <slug>` SHALL требовать обязательный непустой флаг `--why`. Значения, отсутствующие или состоящие только из пробельных символов, MUST отклоняться с ненулевым кодом возврата до создания git worktree, файлов OpenSpec или выполнения сетевых запросов.

#### Scenario: Запуск ctx agent start без флага --why отклоняется
- **WHEN** агент вызывает `ctx agent start demo-feature` без флага `--why`
- **THEN** команда завершается с ненулевым кодом возврата и понятным сообщением об обязательности `--why`
- **AND** git worktree и каталог `openspec/changes/demo-feature` не создаются

#### Scenario: Запуск ctx agent start с пробельным --why отклоняется
- **WHEN** агент вызывает `ctx agent start demo-feature --why "   "`
- **THEN** команда завершается с ненулевым кодом возврата до создания worktree и сетевых вызовов

#### Scenario: Запуск ctx agent start с непустым --why выполняется успешно
- **WHEN** агент вызывает `ctx agent start demo-feature --why "Добавить строгие контракты CLI"`
- **THEN** команда создает worktree и каркас OpenSpec в штатном режиме

### Requirement: Обязательное содержимое и канонический URL при создании предложения

Команды `ctx agent propose` и `ctx agent proposal create` SHALL требовать ровно один непустой источник содержимого: `--body` или `--body-file`. После успешного создания предложения обе команды MUST возвращать прямую каноническую ссылку `<baseURL>/proposals/<id>` в текстовом выводе и включать поле `url` со значением `<baseURL>/proposals/<id>` в режиме `--json`.

#### Scenario: Создание предложения без --body и без --body-file отклоняется
- **WHEN** агент вызывает `ctx agent propose "Заголовок"` или `ctx agent proposal create --title "Заголовок"` без `--body` и `--body-file`
- **THEN** команда завершается с ненулевым кодом возврата до выполнения HTTP-запроса

#### Scenario: Одновременная передача --body и --body-file отклоняется
- **WHEN** агент вызывает `ctx agent propose "Заголовок" --body "текст" --body-file body.md` или аналогично `ctx agent proposal create`
- **THEN** команда завершается с ненулевым кодом возврата до выполнения HTTP-запроса

#### Scenario: Текстовый вывод содержит каноническую ссылку на предложение
- **WHEN** агент создает предложение через `ctx agent propose "Заголовок" --body "Описание"` или `ctx agent proposal create --title "Заголовок" --body "Описание"` и сервер возвращает предложение с `id="prop-123"`
- **THEN** команда завершается с кодом возврата 0
- **AND** стандартный вывод содержит прямую ссылку `<baseURL>/proposals/prop-123`

#### Scenario: JSON-вывод содержит поле url и поля ProposalRecord
- **WHEN** агент создает предложение с флагом `--json` через `ctx agent propose` или `ctx agent proposal create` и сервер возвращает `id="prop-123"`
- **THEN** стандартный вывод является валидным JSON-объектом
- **AND** JSON-объект содержит поля `id`, `kind`, `status`, `title`, `blob_sha256` и поле `"url": "<baseURL>/proposals/prop-123"`

### Requirement: Ожидание решения по предложению через ctx agent proposal wait

CLI SHALL предоставлять команду `ctx agent proposal wait <id> [--timeout 10m] [--json]`, которая ожидает перехода предложения в терминальный статус (`approved` или `rejected`) посредством подписки на SSE-события Control Plane (`proposal.approved`, `proposal.rejected`) с начальной проверкой состояния и периодическим fallback-опросом `GET /api/v1/proposals/{id}`.

#### Scenario: Предложение утверждено во время ожидания по SSE
- **WHEN** агент запускает `ctx agent proposal wait prop-123 --timeout 10m`, исходный статус предложения `pending`, а затем Control Plane публикует SSE-событие `proposal.approved` для `prop-123`
- **THEN** команда завершается с кодом возврата 0
- **AND** выводит подтверждение утверждения и каноническую ссылку `<baseURL>/proposals/prop-123`

#### Scenario: Предложение отклонено с указанием причины
- **WHEN** агент запускает `ctx agent proposal wait prop-123`, и предложение переходит в статус `rejected` с `reason="Недостаточно обоснования"`
- **THEN** команда завершается с ненулевым кодом возврата
- **AND** выводит причину отклонения `"Недостаточно обоснования"`

#### Scenario: Предложение уже находится в терминальном статусе до старта ожидания
- **WHEN** агент запускает `ctx agent proposal wait prop-123 --json`, а предложение уже имеет статус `approved`
- **THEN** команда немедленно завершается с кодом возврата 0 без ожидания SSE
- **AND** выводит JSON-объект с полями `ProposalRecord` и `"url": "<baseURL>/proposals/prop-123"`

#### Scenario: Предложение отклонено в режиме --json
- **WHEN** агент запускает `ctx agent proposal wait prop-123 --json`, а предложение переходит в статус `rejected` с причиной `"Нужна доработка"`
- **THEN** в стандартный вывод записывается JSON-объект со статусом `"rejected"`, полем `"reason": "Нужна доработка"` и полем `"url"`
- **AND** команда завершается с ненулевым кодом возврата

#### Scenario: Превышение таймаута ожидания
- **WHEN** агент запускает `ctx agent proposal wait prop-123 --timeout 100ms`, и предложение остается в статусе `pending` до истечения таймаута
- **THEN** команда завершается с ненулевым кодом возврата и сообщением о таймауте ожидания

#### Scenario: Несуществующее предложение завершает ожидание немедленно
- **WHEN** агент запускает `ctx agent proposal wait unknown-id`, и Control Plane возвращает HTTP 404
- **THEN** команда немедленно завершается с ненулевым кодом возврата без ожидания таймаута

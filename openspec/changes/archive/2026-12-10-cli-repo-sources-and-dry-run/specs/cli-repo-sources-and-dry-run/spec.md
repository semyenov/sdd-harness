# Specification: CLI-управление репозиториями (`ctx repo add/list/sync`) и `--dry-run`

## ADDED Requirements

### Requirement: Регистрация Git-источника через `ctx repo add`

CLI `ctx repo add` MUST позволять зарегистрировать или обновить локальный Git-репозиторий как источник типа `git` через `POST /api/v1/sources` без привязки к конкретным проектам, используя абсолютный путь репозитория, имя источника (по умолчанию базовое имя каталога), ветку (по умолчанию `HEAD`) и `allowlist` (по умолчанию `DefaultAllowlist`).

#### Scenario: Регистрация нового Git-репозитория с параметрами по умолчанию
- **WHEN** администратор выполняет `ctx repo add /path/to/any-repo`
- **THEN** CLI проверяет, что путь является валидным Git-репозиторием, и отправляет `POST /api/v1/sources` с `kind: "git"`, `name: "any-repo"`, `config.local_path: "/path/to/any-repo"`, `config.branch: "HEAD"` и `config.allowlist: DefaultAllowlist`
- **AND** выводит подтверждение регистрации (или JSON при `--json`).

#### Scenario: Регистрация с пользовательским allowlist и флагом `--sync-now`
- **WHEN** администратор выполняет `ctx repo add /path/to/any-repo --name custom-src --branch main --allowlist docs/ --allowlist README.md --sync-now`
- **THEN** CLI отправляет `POST /api/v1/sources` с указанными `name`, `branch`, `allowlist` и `sync_now: true`.

#### Scenario: Отказ при отсутствии прав администратора
- **WHEN** пользователь без роли `admin` выполняет `ctx repo add /path/to/any-repo`
- **AND** `ctx-serve` возвращает `403 Forbidden`
- **THEN** CLI завершается с ненулевым кодом возврата и понятным сообщением о необходимости прав администратора.

### Requirement: Просмотр зарегистрированных Git-источников через `ctx repo list`

CLI `ctx repo list` MUST получать список источников через `GET /api/v1/sources` и отображать зарегистрированные Git-источники (имя, `local_path`, `branch`, статус `enabled`, время последней синхронизации и `last_error`), поддерживая `--json` и `--kind git|all`.

#### Scenario: Вывод списка Git-источников в текстовом и JSON форматах
- **WHEN** пользователь выполняет `ctx repo list`
- **THEN** CLI запрашивает `GET /api/v1/sources`, фильтрует источники с `kind == "git"` и выводит их таблицу/список
- **AND** при выполнении `ctx repo list --json` выводит валидный JSON со списком источников.

#### Scenario: Обратная совместимость `ctx agent repo`
- **WHEN** агент выполняет `ctx agent repo list` или `ctx agent repo sync`
- **THEN** команды продолжают работать с реестром архитектурных манифестов (`openspec/architecture.yaml`) без изменения контракта.

### Requirement: Запуск синхронизации через `ctx repo sync`

CLI `ctx repo sync` MUST запускать синхронизацию указанного источника (или всех активных источников, если имя не передано) через `POST /api/v1/sources/sync`, поддерживая флаги `--republish-openviking` и `--json`.

#### Scenario: Синхронизация конкретного источника по имени
- **WHEN** пользователь выполняет `ctx repo sync my-repo`
- **THEN** CLI отправляет `POST /api/v1/sources/sync` с `{"source_name": "my-repo"}`
- **AND** сообщает о постановке синхронизации в очередь.

#### Scenario: Синхронизация всех активных источников
- **WHEN** пользователь выполняет `ctx repo sync` без позиционного аргумента
- **THEN** CLI отправляет `POST /api/v1/sources/sync` с пустым `source_name`.

### Requirement: Локальный read-only предпросмотр `--dry-run` для индексации, секретов и PII

Флаг `--dry-run` в `ctx repo add --dry-run` и `ctx repo sync --dry-run` MUST выполнять локальный детерминированный анализ Git-дерева через `gitsource.DryRun` без каких-либо HTTP-запросов на запись, без изменений в PostgreSQL, OpenViking или `audit_events`.

#### Scenario: Предпросмотр allowlist и `.ctxignore`
- **WHEN** пользователь запускает `ctx repo add /path/to/repo --dry-run` или `ctx repo sync --path /path/to/repo --dry-run`
- **THEN** отчет точно разделяет `.md`-файлы на: включенные в индексацию (`Included`), исключенные по `allowlist` (`ExcludedByAllowlist`) и исключенные по `.ctxignore` (`ExcludedByCtxIgnore`)
- **AND** не выполняется никаких мутирующих вызовов API или записей в хранилище.

#### Scenario: Fail-closed блокировка секретов без утечки значений
- **WHEN** в одном из `.md`-файлов репозитория присутствует секрет (например, приватный ключ или Bearer-токен)
- **AND** пользователь запускает `ctx repo sync --path /path/to/repo --dry-run` (в текстовом режиме или с `--json`)
- **THEN** файл попадает в `BlockedSecrets` с указанием относительного пути, `RuleID` и номера строки
- **AND** исходное значение секрета НИКОГДА не присутствует в stdout, stderr или JSON-отчете.

#### Scenario: Отчет о маскировании PII без утечки исходных данных
- **WHEN** в одном из `.md`-файлов репозитория присутствуют персональные данные (email, телефон, ИНН, СНИЛС, карта и др.)
- **AND** пользователь запускает `ctx repo sync --path /path/to/repo --dry-run`
- **THEN** файл попадает в `Included` с картой `PIIRedactions` (категория PII -> количество замен)
- **AND** исходные значения PII НИКОГДА не присутствуют в stdout, stderr или JSON-отчете.

#### Scenario: Fail-closed при недоступном сканере секретов
- **WHEN** `gitsource.DryRun` вызывается с `scanner == nil`
- **THEN** функция немедленно возвращает ошибку `secret scanner unavailable` и не возвращает список разрешенных к индексации файлов.

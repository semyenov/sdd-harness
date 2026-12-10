# Spec: postgres-backups-and-restore

## ADDED Requirements

### Requirement: Безопасное создание резервной копии PostgreSQL
Система SHALL создавать резервную копию PostgreSQL 17 через нативный бинарник `pg_dump` (`os/exec` с явным срезом аргументов, без shell-интерполяции) в custom format (`--format=custom --no-owner --no-acl`), передавая учетные данные исключительно через переменные окружения процесса (`PGHOST`, `PGPORT`, `PGUSER`, `PGPASSWORD`, `PGDATABASE`, `PGSSLMODE`), и атомарно записывать файл `.dump` и `.manifest.json` с SHA-256 и версией схемы `goose_db_version`.

#### Scenario: Успешное создание дампа и манифеста
- **WHEN** оператор вызывает `ctx backup create --dir <backup_dir>` с валидным `DATABASE_URL`
- **THEN** запускается `pg_dump` без пароля в аргументах командной строки, в `<backup_dir>` атомарно создаются файлы `ctx-pg-<timestamp>-v<schema>.dump` и `ctx-pg-<timestamp>-v<schema>.manifest.json` с правами `0600`, а манифест содержит корректный `sha256`, `size_bytes`, `schema_version` и `created_at`

#### Scenario: Ошибка `pg_dump` не оставляет поврежденных артефактов
- **WHEN** `pg_dump` завершается с ненулевым кодом возврата
- **THEN** временные `.tmp` файлы удаляются, ни `.dump`, ни `.manifest.json` не создаются, а сообщение об ошибке не содержит сырой пароль из `DATABASE_URL`

### Requirement: Fail-closed верификация резервной копии
Система SHALL проверять целостность резервной копии по SHA-256 из `.manifest.json` и структурную валидность архива через `pg_restore --list`, завершаясь с ошибкой при любом расхождении.

#### Scenario: Успешная верификация неповрежденного бэкапа
- **WHEN** оператор вызывает `ctx backup verify <manifest_path>` для валидной пары `.dump` и `.manifest.json`
- **THEN** SHA-256 файла `.dump` совпадает с `manifest.sha256`, `pg_restore --list` завершается с кодом 0, и команда возвращает успешный статус

#### Scenario: Отказ при подмене или повреждении файла дампа
- **WHEN** содержимое файла `.dump` изменено после создания и оператор вызывает `ctx backup verify <manifest_path>`
- **THEN** проверка SHA-256 завершается с ошибкой (fail-closed) до запуска `pg_restore`

### Requirement: Безопасное восстановление PostgreSQL
Система SHALL выполнять восстановление через нативный `pg_restore --clean --if-exists --no-owner --no-acl --single-transaction` только после успешной fail-closed верификации SHA-256 и явного подтверждения оператора, а также поддерживать режим `--dry-run`.

#### Scenario: Блокировка восстановления при невалидном SHA-256
- **WHEN** оператор вызывает `ctx backup restore <manifest_path> --yes` для поврежденного бэкапа
- **THEN** команда завершается с ошибкой на этапе верификации SHA-256 и не запускает `pg_restore` для записи в целевую БД

#### Scenario: Режим dry-run не изменяет целевую БД
- **WHEN** оператор вызывает `ctx backup restore <manifest_path> --dry-run` для валидного бэкапа
- **THEN** выполняется верификация бэкапа и выводится план восстановления (целевая БД и версия схемы), но модифицирующий `pg_restore` не запускается

#### Scenario: Успешное восстановление с явным подтверждением
- **WHEN** оператор вызывает `ctx backup restore <manifest_path> --yes` для валидного бэкапа
- **THEN** выполняется верификация, после чего `pg_restore` восстанавливает схему и данные в целевую БД в одной транзакции без передачи пароля в аргументах CLI

### Requirement: Ротация резервных копий
Система SHALL поддерживать удаление устаревших резервных копий (`ctx backup prune` и автоматическая ротация в `ctx-serve`) с сохранением минимум `keep-last` последних валидных снимков и всех снимков моложе `retention-days`.

#### Scenario: Ротация сохраняет минимальное число последних копий
- **WHEN** в каталоге бэкапов находится 10 валидных снимков старше 30 дней и вызывается `ctx backup prune --keep-last 3 --retention-days 30`
- **THEN** 3 самых новых пары `.dump` и `.manifest.json` сохраняются, а 7 старых пар удаляются

#### Scenario: Ротация в режиме dry-run ничего не удаляет
- **WHEN** вызывается `ctx backup prune --keep-last 3 --retention-days 30 --dry-run`
- **THEN** команда выводит список файлов, подлежащих удалению, но все файлы остаются на диске

### Requirement: Автоматические бэкапы и наблюдаемость в `/health` и `ctx doctor`
Сервер `ctx-serve` SHALL при заданном `BACKUP_DIR` периодически создавать бэкапы и выполнять ротацию, публиковать статус свежести в опциональных полях `GET /health`, а `ctx doctor` SHALL отображать read-only проверку `postgres_backup`.

#### Scenario: Свежий бэкап отражается как ok в `/health` и `ctx doctor`
- **WHEN** в `ctx-serve` включен `BACKUP_DIR` и последний успешный бэкап создан в пределах допустимого интервала
- **THEN** `GET /health` возвращает `backup_enabled: true`, `backup_status: "ok"` и `last_backup_at`, а `ctx doctor` включает проверку `postgres_backup` со статусом `ok`

#### Scenario: Устаревший бэкап вызывает предупреждение в `ctx doctor`
- **WHEN** в `ctx-serve` включен `BACKUP_DIR`, но `GET /health` возвращает `backup_status: "stale"` или `"error"`
- **THEN** `ctx doctor` включает проверку `postgres_backup` со статусом `warn` и подсказкой по диагностике и ручному запуску `ctx backup create`

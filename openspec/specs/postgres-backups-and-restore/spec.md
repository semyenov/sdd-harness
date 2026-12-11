# Spec: postgres-backups-and-restore

## Requirements

### Requirement: Безопасное создание резервной копии PostgreSQL
Система SHALL создавать резервную копию PostgreSQL 17 через нативный бинарник `pg_dump` (`os/exec` с явным срезом аргументов, без shell-интерполяции) в custom format (`--format=custom --no-owner --no-acl`), передавая учетные данные и TLS/mTLS параметры подключения исключительно через очищенные переменные окружения процесса (`PGHOST`, `PGPORT`, `PGUSER`, `PGPASSWORD`, `PGDATABASE`, `PGSSLMODE`, `PGSSLROOTCERT`, `PGSSLCERT`, `PGSSLKEY`, `PGCHANNELBINDING`), и атомарно записывать файлы `.dump` и `.manifest.json` с правами `0600`, SHA-256 и версией схемы `goose_db_version`.

При создании временных файлов `Create` MUST использовать `os.CreateTemp(dir, ...)` (`0600`, семантика `O_EXCL`), исключая следование по симлинкам и перезапись при конкурентных запусках, а идентификатор бэкапа MUST включать уникальный суффикс (`ctx-pg-<timestamp>-v<schema>-<rand8>`), гарантирующий отсутствие коллизий при множественных вызовах в пределах одной секунды. После `os.Rename` файла `.dump` и после `os.Rename` файла `.manifest.json` система MUST выполнять `fsync` родительского каталога бэкапов. Если `SchemaVersion == 0` и получение версии схемы через `SchemaVersionFn` или `querySchemaVersionFromDSN` завершается с ошибкой, `Create` MUST завершаться fail-closed с ошибкой (без утечки сырого пароля из `DATABASE_URL`) и MUST NOT молча записывать манифест с `schema_version: 0`.

#### Scenario: Успешное создание дампа и манифеста
- **WHEN** оператор вызывает `ctx backup create --dir <backup_dir>` с валидным `DATABASE_URL`
- **THEN** запускается `pg_dump` без пароля в аргументах командной строки, в `<backup_dir>` атомарно создаются файлы `ctx-pg-<timestamp>-v<schema>-<rand8>.dump` и `ctx-pg-<timestamp>-v<schema>-<rand8>.manifest.json` с правами `0600`, родительский каталог синхронизируется через `fsync`, а манифест содержит корректный `sha256`, `size_bytes`, `schema_version` и `created_at`

#### Scenario: Ошибка `pg_dump` не оставляет поврежденных артефактов
- **WHEN** `pg_dump` завершается с ненулевым кодом возврата
- **THEN** временные `.tmp` файлы удаляются, ни `.dump`, ни `.manifest.json` не создаются, а сообщение об ошибке не содержит сырой пароль из `DATABASE_URL`

#### Scenario: Повторное и конкурентное создание бэкапов в одну секунду не перезаписывает артефакты и не следует симлинкам
- **GIVEN** в каталоге бэкапов заранее присутствует посторонний симлинк, а часы `Now` возвращают одинаковую секунду для нескольких вызовов `Create`
- **WHEN** `Create` вызывается несколько раз (включая конкурентный запуск) в пределах одной секунды
- **THEN** каждый вызов создает уникальные временные файлы через `os.CreateTemp` (`0600`, `O_EXCL`) и сохраняет отдельные пары `.dump` и `.manifest.json` с уникальными `backup_id`, не перезаписывая друг друга и не изменяя цель постороннего симлинка

#### Scenario: Ошибка определения версии схемы завершает `Create` fail-closed без утечки пароля
- **GIVEN** `CreateOptions.SchemaVersion` равен `0` и `SchemaVersionFn` (или `querySchemaVersionFromDSN`) возвращает ошибку, содержащую пароль из `DATABASE_URL`
- **WHEN** вызывается `Create`
- **THEN** `Create` возвращает ошибку, не содержит сырой пароль в тексте ошибки, не запускает `pg_dump` и не оставляет временных или финальных файлов в каталоге бэкапов

### Requirement: Fail-closed верификация резервной копии
Система SHALL проверять целостность резервной копии по SHA-256 из `.manifest.json` и структурную валидность архива через `pg_restore --list`, завершаясь с ошибкой при любом расхождении.

`ReadManifest` MUST проверять через `os.Lstat`, что путь манифеста указывает на обычный файл (не симлинк), отклонять `dump_file`, равный `"."` или `".."`, содержащий `/`, `\` или NUL, содержащий краевые пробелы или не удовлетворяющий `filepath.Clean(m.DumpFile) == m.DumpFile`, а также проверять, что `sha256` декодируется через `hex.DecodeString` ровно в 32 байта. `List` и `Verify` MUST проверять через `os.Lstat`, что и манифест, и файл дампа являются обычными файлами (не симлинками) внутри каталога бэкапов, до чтения, хэширования или запуска `pg_restore`. При вызове `pg_restore --list` в `Verify` система MUST очищать все внешние переменные окружения с префиксом `PG` (не передавая сырой `os.Environ()`).

#### Scenario: Успешная верификация неповрежденного бэкапа
- **WHEN** оператор вызывает `ctx backup verify <manifest_path>` для валидной пары `.dump` и `.manifest.json`
- **THEN** SHA-256 файла `.dump` совпадает с `manifest.sha256`, `pg_restore --list` завершается с кодом 0, и команда возвращает успешный статус

#### Scenario: Отказ при подмене или повреждении файла дампа
- **WHEN** содержимое файла `.dump` изменено после создания и оператор вызывает `ctx backup verify <manifest_path>`
- **THEN** проверка SHA-256 завершается с ошибкой (fail-closed) до запуска `pg_restore`

#### Scenario: Отклонение невалидных `dump_file` и не-hex `sha256` в `ReadManifest`
- **GIVEN** манифесты содержат `dump_file` со значением `"."`, `".."`, `"../escape.dump"`, `"sub\\x.dump"` или `" a.dump "` либо `sha256` длиной 64 символа с не-hex символами
- **WHEN** вызывается `ReadManifest`
- **THEN** каждый такой манифест отклоняется fail-closed с ошибкой валидации

#### Scenario: Блокировка симлинков в `List` и `Verify` (anti-symlink containment)
- **GIVEN** в каталоге бэкапов файл `.manifest.json` или указанный в манифесте `.dump` является симлинком на внешний файл
- **WHEN** вызываются `List` и `Verify`
- **THEN** `List` помечает такую запись как `Valid: false` без чтения цели симлинка, а `Verify` завершается с ошибкой до хэширования и до запуска `pg_restore`

#### Scenario: `Verify` очищает внешние переменные окружения `PG*` перед запуском `pg_restore --list`
- **GIVEN** в окружении процесса установлены `PGPASSWORD`, `PGHOST`, `PGSSLROOTCERT` и `PGPASSFILE`
- **WHEN** выполняется `Verify` для валидного бэкапа с включенным `pg_restore --list`
- **THEN** в окружении, переданном `Runner.Run` для `pg_restore --list`, отсутствуют любые переменные с префиксом `PG`, при сохранении обычных системных переменных (например `PATH`)

### Requirement: Безопасное восстановление PostgreSQL
Система SHALL выполнять восстановление через нативный `pg_restore --clean --if-exists --no-owner --no-acl --single-transaction` только после успешной fail-closed верификации SHA-256 и явного подтверждения оператора, передавая разобранные учетные данные и TLS/mTLS параметры через очищенное окружение `PG*` и ограничивая выполнение настраиваемым таймаутом команды, а также поддерживать режим `--dry-run`.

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
Система SHALL поддерживать удаление устаревших резервных копий (`ctx backup prune` и автоматическая ротация в `ctx-serve`) с сохранением минимум `keep-last` последних валидных снимков и всех снимков моложе `retention-days`. Перед удалением каждой устаревшей пары `Prune` MUST проверять через `os.Lstat`, что `.dump` и `.manifest.json` являются обычными файлами внутри каталога бэкапов (не симлинками), проверять и пробрасывать ошибки `os.Remove` (допуская `os.ErrNotExist` только когда файл уже отсутствует) и MUST NOT включать в `PruneResult.Deleted` резервные копии, удаление которых завершилось ошибкой.

#### Scenario: Ротация сохраняет минимальное число последних копий
- **WHEN** в каталоге бэкапов находится 10 валидных снимков старше 30 дней и вызывается `ctx backup prune --keep-last 3 --retention-days 30`
- **THEN** 3 самых новых пары `.dump` и `.manifest.json` сохраняются, а 7 старых пар удаляются

#### Scenario: Ротация в режиме dry-run ничего не удаляет
- **WHEN** вызывается `ctx backup prune --keep-last 3 --retention-days 30 --dry-run`
- **THEN** команда выводит список файлов, подлежащих удалению, но все файлы остаются на диске

#### Scenario: `Prune` отклоняет симлинки и пробрасывает ошибки `os.Remove` без ложных записей в `Deleted`
- **GIVEN** устаревший бэкап подлежит удалению, но удаление файла завершается ошибкой прав доступа (или путь был подменен симлинком)
- **WHEN** вызывается `Prune` с `DryRun: false`
- **THEN** `Prune` возвращает ненулевую ошибку, не удаляет цель симлинка и не включает неудаленный `backup_id` в `PruneResult.Deleted`

### Requirement: Автоматические бэкапы и наблюдаемость в `/health` и `ctx doctor`
Сервер `ctx-serve` SHALL при заданном `BACKUP_DIR` периодически создавать бэкапы и выполнять ротацию, публиковать статус свежести в опциональных полях `GET /health`, а `ctx doctor` SHALL отображать read-only проверку `postgres_backup`.

#### Scenario: Свежий бэкап отражается как ok в `/health` и `ctx doctor`
- **WHEN** в `ctx-serve` включен `BACKUP_DIR` и последний успешный бэкап создан в пределах допустимого интервала
- **THEN** `GET /health` возвращает `backup_enabled: true`, `backup_status: "ok"` и `last_backup_at`, а `ctx doctor` включает проверку `postgres_backup` со статусом `ok`

#### Scenario: Устаревший бэкап вызывает предупреждение в `ctx doctor`
- **WHEN** в `ctx-serve` включен `BACKUP_DIR`, но `GET /health` возвращает `backup_status: "stale"` или `"error"`
- **THEN** `ctx doctor` включает проверку `postgres_backup` со статусом `warn` и подсказкой по диагностике и ручному запуску `ctx backup create`

### Requirement: Ограничение времени выполнения команд бэкапа и защита `Manager.opMu` от вечной блокировки
Операции `Create`, `Verify`, `Restore` и `Manager.CreateNow` SHALL ограничивать время выполнения нативных команд `pg_dump` и `pg_restore` через `context.WithTimeout` с настраиваемым полем `CommandTimeout` (по умолчанию `DefaultCommandTimeout = 10m`, если `CommandTimeout <= 0`). При превышении таймаута зависший вызов MUST завершиться с ошибкой таймаута, удалить временные файлы, освободить мьютекс `Manager.opMu`, зафиксировать `backup_status: "error"` и не блокировать последующие вызовы `CreateNow` и `PruneNow`.

#### Scenario: Таймаут зависшего `pg_dump` освобождает `Manager.opMu` и переводит статус в `error`
- **GIVEN** `Manager` сконфигурирован с коротким `CommandTimeout` (например `50ms`) и `Runner` блокируется до отмены `ctx`
- **WHEN** вызывается `Manager.CreateNow(context.Background())`
- **THEN** вызов завершается с ошибкой `context.DeadlineExceeded` в пределах таймаута, `Manager.Status()` возвращает `backup_status: "error"`, а последующий вызов `Manager.PruneNow` или `Manager.CreateNow` не блокируется на `opMu`

#### Scenario: Таймаут зависшего `pg_restore` прерывает `Verify` и `Restore`
- **GIVEN** `VerifyOptions.CommandTimeout` и `RestoreOptions.CommandTimeout` заданы в `50ms`, а `Runner` блокируется при запуске `pg_restore` до отмены `ctx`
- **WHEN** вызываются `Verify` и `Restore` с `context.Background()`
- **THEN** обе операции завершаются с ошибкой `context.DeadlineExceeded` в пределах таймаута

### Requirement: Проброс TLS и mTLS параметров PostgreSQL DSN в окружение `PG*`
`ParseDSN` и `ConnParams.SafeEnv` (`internal/backup/dsn.go`) SHALL извлекать из query-параметров `DATABASE_URL` параметры `sslmode`, `sslrootcert`, `sslcert`, `sslkey` и `channel_binding`, очищать все внешние переменные `PG*` из базового окружения и передавать непустые разобранные значения как `PGSSLMODE`, `PGSSLROOTCERT`, `PGSSLCERT`, `PGSSLKEY` и `PGCHANNELBINDING`.

#### Scenario: Разбор и проброс параметров TLS/mTLS из `DATABASE_URL` в окружение `PG*`
- **GIVEN** `DATABASE_URL` содержит `sslmode=verify-full&sslrootcert=/etc/ssl/ca.crt&sslcert=/etc/ssl/client.crt&sslkey=/etc/ssl/client.key&channel_binding=require`, а в базовом окружении заданы устаревшие `PGPASSWORD=old`, `PGSSLROOTCERT=/wrong/ca.crt` и `PGHOST=wrong`
- **WHEN** вызываются `ParseDSN` и `SafeEnv`
- **THEN** все внешние `PG*` переменные удаляются, а в итоговом окружении присутствуют точные значения `PGSSLMODE=verify-full`, `PGSSLROOTCERT=/etc/ssl/ca.crt`, `PGSSLCERT=/etc/ssl/client.crt`, `PGSSLKEY=/etc/ssl/client.key` и `PGCHANNELBINDING=require`

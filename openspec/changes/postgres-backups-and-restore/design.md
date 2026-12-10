# Design: Резервное копирование и восстановление CTX Hub (PostgreSQL)

## Архитектурный обзор

Механизм резервного копирования строится вокруг единого Go-пакета `internal/backup`, который используется в двух точках:
1. CLI `ctx backup` (`cmd/ctx`) -- для ручного создания, просмотра, верификации, восстановления и очистки резервных копий оператором.
2. Сервер `ctx-serve` (`cmd/ctx-serve`) -- для автоматического периодического создания бэкапов, ротации старых копий и публикации метаданных свежести в `GET /health`.

Все операции с PostgreSQL выполняются через нативные бинарники `pg_dump` и `pg_restore` посредством `os/exec.CommandContext` с явными срезами аргументов (`[]string`), без вызова shell (`sh -c`).

## Безопасная передача учетных данных

`DATABASE_URL` (формата `postgres://user:pass@host:port/dbname?sslmode=...`) парсится через `net/url.Parse`:
- В `cmd.Env` передаются только очищенные переменные окружения: `PGHOST`, `PGPORT`, `PGUSER`, `PGPASSWORD`, `PGDATABASE`, `PGSSLMODE` (если задан).
- В `cmd.Args` пароль и полный DSN никогда не передаются.
- В логах, ошибках, JSON-манифесте и ответах `/health` пароль и сырой DSN никогда не фигурируют (максимум имя БД и хост без учетных данных).

## Формат артефактов резервной копии

В каталоге `BACKUP_DIR` (по умолчанию задается флагом `--dir` или env `BACKUP_DIR`) для каждого снимка создается пара файлов с единым базовым именем:
- `ctx-pg-<YYYYMMDDTHHMMSSZ>-v<schema_version>.dump` -- бинарный дамп PostgreSQL в custom format (`pg_dump --format=custom --no-owner --no-acl`).
- `ctx-pg-<YYYYMMDDTHHMMSSZ>-v<schema_version>.manifest.json` -- метаданные снимка.

Структура `Manifest`:
```json
{
  "format_version": 1,
  "backup_id": "ctx-pg-20261210T120000Z-v24",
  "created_at": "2026-12-10T12:00:00Z",
  "database": "context_hub",
  "schema_version": 24,
  "dump_file": "ctx-pg-20261210T120000Z-v24.dump",
  "size_bytes": 1048576,
  "sha256": "<64 hex chars>",
  "pg_dump_version": "pg_dump (PostgreSQL) 17.x"
}
```

### Атомарность записи
1. Дамп пишется в `<dump_file>.tmp` с правами `0600`.
2. После успешного завершения `pg_dump` вычисляется `sha256` и размер `<dump_file>.tmp`, выполняется `Sync()`.
3. `<dump_file>.tmp` переименовывается в `<dump_file>`.
4. Манифест пишется в `<manifest_file>.tmp` (`0600`), синхронизируется и переименовывается в `<manifest_file>`.
5. При любой ошибке временные `.tmp` файлы удаляются, незавершенный бэкап не считается валидным.

## Определение версии схемы (`internal/store`)

В `internal/store` добавляется read-only функция `CurrentSchemaVersion(ctx context.Context, pool *pgxpool.Pool) (int64, error)`:
- Выполняет `SELECT COALESCE(MAX(version_id), 0) FROM goose_db_version WHERE is_applied = true`.
- Также добавляется `LatestEmbeddedSchemaVersion() (int64, error)`, которая парсит имена файлов из `migrationsFS` (`migrations/*.sql`), чтобы при `restore` или `verify` предупреждать о несовпадении версии схемы дампа с текущей версией бинарника.

## Операции пакета `internal/backup`

1. `Create(ctx, opts) (*Manifest, error)`:
   - Определяет `schema_version` (если доступно подключение через `pgxpool` или `psql`-free запрос к `goose_db_version`; через `pgx` из `DATABASE_URL`).
   - Вызывает `pg_dump --format=custom --no-owner --no-acl --file <tmp_dump>`.
   - Считает SHA-256, атомарно фиксирует `.dump` и `.manifest.json`.
2. `List(dir) ([]BackupEntry, error)`:
   - Сканирует `dir`, читает `*.manifest.json`, сортирует по `created_at` по убыванию (новые сверху).
   - Помечает поврежденные манифесты или отсутствующие `.dump`-файлы без падения всего списка.
3. `Verify(ctx, manifestPath, opts) (*VerifyResult, error)`:
   - Читает манифест, проверяет наличие `.dump`.
   - Пересчитывает SHA-256 файла `.dump` и сравнивает с `manifest.sha256` (fail-closed при несовпадении).
   - Если `pg_restore` доступен (и не отключено в unit-тесте), выполняет `pg_restore --list <dump_file>` для проверки структурной целостности архива.
4. `Restore(ctx, manifestPath, opts) error`:
   - Всегда начинает с `Verify` (fail-closed: при несовпадении SHA-256 или ошибке `pg_restore --list` восстановление немедленно прерывается).
   - Если `opts.DryRun == true`, выводит план восстановления (целевая БД, версия схемы дампа vs текущая версия БД) и завершается без изменений.
   - Требует явного подтверждения (`opts.Yes == true` или интерактивное подтверждение в CLI).
   - Вызывает `pg_restore --clean --if-exists --no-owner --no-acl --single-transaction --dbname <db> <dump_file>` с учетными данными в `cmd.Env`.
5. `Prune(dir, policy) (*PruneResult, error)`:
   - Применяет политику хранения: сохранить минимум `KeepLast` (по умолчанию 7) последних валидных бэкапов и все бэкапы моложе `RetentionDays` (по умолчанию 30).
   - Удаляет пары `.dump` + `.manifest.json`, не попадающие под политику. Поддерживает `DryRun`.

## CLI `ctx backup` (`cmd/ctx`)

В `cmd/ctx/main.go` добавляется команда `Backup BackupCmd` в группу `Утверждение и поиск:`:
- `ctx backup create [--dsn ...] [--dir ...] [--json]`
- `ctx backup list [--dir ...] [--json]`
- `ctx backup verify <path> [--json]`
- `ctx backup restore <path> [--dsn ...] [--yes] [--dry-run] [--json]`
- `ctx backup prune [--dir ...] [--keep-last 7] [--retention-days 30] [--dry-run] [--json]`

`--dsn` по умолчанию берется из `DATABASE_URL` (env или локального `.env`).

## Автоматические бэкапы в `ctx-serve` и Docker Compose

- В `ctx-serve` при заданном `BACKUP_DIR` запускается фоновая горутина-планировщик (с контекстом graceful shutdown), выполняющая `backup.Create` и `backup.Prune` с интервалом `BACKUP_INTERVAL` (по умолчанию `24h`, отключается если `BACKUP_DIR` пуст).
- В `deploy/docker/Dockerfile.control-plane` добавляется `postgresql-client` (версии 17) для наличия `pg_dump` и `pg_restore` внутри контейнера `ctx-serve`.
- В `deploy/docker/docker-compose.yml` в сервис `ctx-serve` добавляется volume `postgres_backups:/var/lib/sdd/backups` и переменные окружения `BACKUP_DIR`, `BACKUP_INTERVAL`, `BACKUP_RETENTION_DAYS`, `BACKUP_KEEP_LAST`.

## Интеграция с `/health` и `ctx doctor`

### `GET /health` (`internal/api/server.go`)
В `HealthBody` добавляются опциональные поля (с `omitempty`, не ломая существующих клиентов):
- `backup_enabled` (`bool`, omitempty)
- `backup_status` (`string`, omitempty: `"ok"`, `"stale"`, `"error"`, `"none"`)
- `last_backup_at` (`*time.Time`, omitempty)
- `last_backup_sha256` (`string`, omitempty, первые 12 символов или полный хэш)

### `ctx doctor` (`internal/ctxclient/doctor.go`)
В `RunDoctor` добавляется read-only проверка `postgres_backup`:
- Читает опциональные поля бэкапа из ответа `GET /health` (если `backup_enabled == true`).
- Статус `ok` при `backup_status == "ok"`.
- Статус `warn` при `backup_status == "stale"` или `"none"` или `"error"` с подсказкой `ctx backup create` / проверкой `BACKUP_DIR`.
- Если `backup_enabled` отсутствует или `false`, проверка не выдает ошибку (или не добавляется, чтобы не ломать dev-окружения без настроенных бэкапов).

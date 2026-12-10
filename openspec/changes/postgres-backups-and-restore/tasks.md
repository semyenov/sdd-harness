# Tasks: Резервное копирование и восстановление CTX Hub (PostgreSQL)

## 1. Версия схемы в `internal/store`
- [ ] Добавить `CurrentSchemaVersion(ctx, pool)` для чтения максимального `version_id` из `goose_db_version` (`is_applied = true`).
- [ ] Добавить `LatestEmbeddedSchemaVersion()` для определения максимальной версии из встроенных файлов `migrations/*.sql`.
- [ ] Написать unit- и postgres-тесты для определения версии схемы.

## 2. Ядро резервного копирования (`internal/backup`)
- [ ] Реализовать безопасный парсер `DATABASE_URL` в `PG*` переменные окружения (`cmd.Env`) без передачи пароля в `cmd.Args` и без утечки в логи/ошибки.
- [ ] Реализовать интерфейс `ExecRunner` (с дефолтной реализацией через `os/exec.CommandContext` с явными срезами аргументов) для тестируемости без shell.
- [ ] Реализовать `Create` (вызов `pg_dump -Fc --no-owner --no-acl`, подсчет SHA-256, атомарная запись `.dump` и `.manifest.json` через `.tmp` + `fsync` + `os.Rename`, права `0600`).
- [ ] Реализовать `List` (сканирование каталога, сортировка по `created_at` DESC, устойчивость к битым манифестам).
- [ ] Реализовать `Verify` (fail-closed проверка SHA-256 и структурная проверка `pg_restore --list`).
- [ ] Реализовать `Restore` (обязательный `Verify`, поддержка `DryRun`, явное подтверждение, вызов `pg_restore --clean --if-exists --no-owner --no-acl --single-transaction`).
- [ ] Реализовать `Prune` (политика `KeepLast` + `RetentionDays`, поддержка `DryRun`, удаление пар `.dump` + `.manifest.json`).
- [ ] Написать unit-тесты для всех операций `internal/backup` (включая подмену файла после создания, битый SHA-256, отсутствие пароля в args, атомарность при ошибке `pg_dump`, политику `Prune`).

## 3. CLI `ctx backup` (`cmd/ctx`)
- [ ] Добавить `BackupCmd` (`create`, `list`, `verify`, `restore`, `prune`) в `cmd/ctx/main.go` и отдельный файл `cmd/ctx/backup.go`.
- [ ] Поддержать флаг `--json` для всех подкоманд и безопасный человекочитаемый вывод.
- [ ] Реализовать интерактивное подтверждение для `ctx backup restore` (или `--yes` для неинтерактивного режима).
- [ ] Написать герметичные CLI-тесты (`t.TempDir()`, без обращения к хостовому `~/.ctx`).

## 4. Планировщик в `ctx-serve`, `/health`, `ctx doctor` и Docker
- [ ] Добавить опциональный фоновый планировщик бэкапов и ротации в `cmd/ctx-serve` (конфигурация через `BACKUP_DIR`, `BACKUP_INTERVAL`, `BACKUP_RETENTION_DAYS`, `BACKUP_KEEP_LAST`).
- [ ] Расширить `GET /health` в `internal/api/server.go` опциональными полями `backup_enabled`, `backup_status`, `last_backup_at`, `last_backup_sha256`.
- [ ] Добавить read-only проверку `postgres_backup` в `internal/ctxclient/doctor.go` и покрыть тестами.
- [ ] Обновить `deploy/docker/Dockerfile.control-plane` (установка `postgresql-client` 17) и `deploy/docker/docker-compose.yml` (volume `postgres_backups` и env-переменные).

## 5. Верификация
- [ ] Прогнать `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) и `ctx agent arch check --dir .`.
- [ ] Прогнать интеграционный тест `Create -> Verify -> Restore` на одноразовом PostgreSQL 17 (`SDD_TEST_POSTGRES_DSN=... make test-postgres`) и удалить временный контейнер.

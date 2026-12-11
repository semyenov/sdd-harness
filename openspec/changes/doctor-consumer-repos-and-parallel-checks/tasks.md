# Tasks: doctor-consumer-repos-and-parallel-checks

## 1. Определение репозитория исходников ctx и исправление checkBinaryFreshness

- [x] 1.1 В `internal/ctxclient/doctor.go` реализовать вспомогательные функции `resolveGitToplevel(ctx, dir)` (нативный `git -C <dir> rev-parse --show-toplevel` с явным срезом аргументов и таймаутом) и `isCTXSourceRepo(repoRoot)` (проверка директивы `module github.com/sdd-harness/sdd-harness` в `<repoRoot>/go.mod` без ложного срабатывания на `require`/комментарии и проверка регулярного файла `<repoRoot>/cmd/ctx/main.go`).
- [x] 1.2 В `internal/ctxclient/doctor.go` обновить `checkBinaryFreshness` (и `checkWorktreeHooks`) на работу с общим результатом `resolveGitToplevel`: для consumer-репозиториев возвращать `binaries` со статусом `ok`, информативным описанием пропуска и пустым `Hint` без вызова `git log`; для репозитория исходников `ctx` сохранить сравнение `mtime` бинарников `ctx` и `harnessd` с `HEAD`.

## 2. Параллельное выполнение проверок в RunDoctor с детерминированным порядком

- [x] 2.1 В `internal/ctxclient/doctor.go` перевести `checkControlPlaneAuth` на возврат разрешенного токена во внутреннюю локальную переменную `RunDoctor` (без включения токена в `DoctorReport` и без повторного чтения `credentials.json`/`.env`).
- [x] 2.2 В `internal/ctxclient/doctor.go` распараллелить независимые проверки в `RunDoctor` через `sync.WaitGroup` (ветка Hub: параллельные `control_plane` + `auth` -> условный `openviking_observer`; параллельно с ними `harnessd`, `hooks_ipc`, git-группа `binaries`/`hooks`, `audit_spool`, `mcp_config`) с изолированными слотами результатов и последовательной сборкой `DoctorReport.Checks` в строго каноническом порядке.

## 3. Герметичные автоматизированные тесты

- [x] 3.1 В `internal/ctxclient/auth_doctor_test.go` обновить существующие фикстуры проверки устаревших бинарников (`TestRunDoctorChecksAndNoSecretLeakage`, `TestRunDoctorReadOnlyAuditSpoolSubdirHooksLookPathBinariesAndSecretHygiene`), чтобы они использовали хелпер репозитория исходников `ctx` (`go.mod` + `cmd/ctx/main.go`).
- [x] 3.2 В `internal/ctxclient/auth_doctor_test.go` (и при необходимости в `cmd/ctx/auth_doctor_test.go`) добавить герметичные тесты (`t.TempDir()`, `HOME`/`CTX_HOME`/`SDD_CREDENTIALS_PATH`/`SDD_CONFIG_PATH`, локальный `httptest.NewServer`, без обращения к хостовому `~/.ctx` и `.worktrees/`), покрывающие все позитивные и негативные сценарии спецификации.

## 4. Верификация

- [x] 4.1 Выполнить `go test -race ./internal/ctxclient/... ./cmd/ctx/...`.
- [x] 4.2 Выполнить `ctx agent spec validate --dir . --change doctor-consumer-repos-and-parallel-checks`.
- [x] 4.3 Выполнить `make check` и `ctx agent arch check --dir .`.

## Scenario -> Test Mapping

| Scenario | Test Function | File |
| --- | --- | --- |
| Consumer-репозиторий со старым бинарником ctx не получает ложный WARN | `TestRunDoctorConsumerRepoSkipsBinaryFreshnessWarn` | `internal/ctxclient/auth_doctor_test.go` |
| Consumer Go-репозиторий с зависимостью require на sdd-harness не считается репозиторием исходников ctx | `TestRunDoctorConsumerGoRepoRequiringSDDHarnessSkipsBinaryWarn` | `internal/ctxclient/auth_doctor_test.go` |
| Репозиторий исходников ctx с устаревшим бинарником сохраняет статус WARN | `TestRunDoctorCTXSourceRepoDetectsStaleBinaries` | `internal/ctxclient/auth_doctor_test.go` |
| Не-git каталог и репозиторий исходников ctx без коммитов не дают ошибок | `TestRunDoctorNonGitAndEmptyCTXSourceRepoSkipBinaries` | `internal/ctxclient/auth_doctor_test.go` |
| Независимые проверки RunDoctor выполняются параллельно и сокращают суммарное время | `TestRunDoctorExecutesIndependentChecksConcurrently` | `internal/ctxclient/auth_doctor_test.go` |
| Порядок проверок в DoctorReport.Checks детерминирован при разной длительности ответов | `TestRunDoctorPreservesDeterministicCheckOrder` | `internal/ctxclient/auth_doctor_test.go` |
| Зависимая проверка openviking_observer пропускается при отказе control_plane или auth | `TestRunDoctorSkipsObserverOnControlPlaneOrAuthFailure` | `internal/ctxclient/auth_doctor_test.go` |
| Отмена контекста корректно прерывает параллельные проверки без утечки горутин и записи на диск | `TestRunDoctorRespectsContextCancellationReadOnly` | `internal/ctxclient/auth_doctor_test.go` |

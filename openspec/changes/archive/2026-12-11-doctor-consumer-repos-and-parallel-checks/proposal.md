# Proposal: doctor-consumer-repos-and-parallel-checks

## Why

В текущей реализации `ctx doctor` (`internal/ctxclient/doctor.go`) существуют две практические проблемы, ухудшающие диагностику в командных репозиториях:

1. Ложное предупреждение `WARN` в consumer-репозиториях: функция `checkBinaryFreshness` (`internal/ctxclient/doctor.go:466-529`) сравнивает время модификации (`mtime`) исполняемого файла `ctx` (и `harnessd`) со временем последнего коммита `HEAD` текущего git-каталога (`git log -1 --format=%ct`). В любом consumer-репозитории (например, `riskint/*` или иных прикладных сервисах) коммиты не имеют отношения к сборке бинарника `ctx`, из-за чего `ctx doctor` стабильно выдает ложный `[WARN] binaries` с неприменимой подсказкой `make reload-cp && make install-local`.
2. Последовательное выполнение независимых проверок: функция `RunDoctor` (`internal/ctxclient/doctor.go:61-156`) запускает сетевые HTTP-проверки (`control_plane`, `auth`, `openviking_observer`), Unix-сокет проверки (`harnessd`, `hooks_ipc`), git-проверки (`binaries`, `hooks`) и файловые проверки (`audit_spool`, `mcp_config`) строго последовательно. Суммирование задержек увеличивает общее время отклика `ctx doctor` и создает риск превышения 5-секундного таймаута в интерактивном помощнике `internal/tui/inlinehelper`.

Утвержденное командное предложение: `591ea3dd-3646-49a1-b1df-8974ce1d7ba0` ("Исправление ложных WARN в ctx doctor для consumer-репозиториев и распараллеливание проверок").

## What Changes

- `internal/ctxclient/doctor.go`:
  - Добавить детерминированное определение репозитория исходников `ctx` (`isCTXSourceRepo`) по корню git-репозитория (`git -C <dir> rev-parse --show-toplevel`), наличию `go.mod` с директивой `module github.com/sdd-harness/sdd-harness` и регулярного файла `cmd/ctx/main.go`.
  - В `checkBinaryFreshness` выполнять сравнение `mtime` бинарников `ctx` и `harnessd` с `HEAD` только внутри репозитория исходников `ctx`. В consumer-репозиториях пропускать сравнение `mtime` без вызова `git log` и возвращать проверку `binaries` со статусом `ok`, информативным описанием пропуска и пустым `Hint`.
  - Распараллелить независимые проверки в `RunDoctor` средствами стандартной библиотеки Go (`sync.WaitGroup`):
    - запускать параллельно группы `control_plane` (+ in-memory `postgres_backup`), `auth`, `harnessd`, `hooks_ipc`, git-проверки (`binaries` + `hooks` с общим однократным разрешением `git rev-parse --show-toplevel`), `audit_spool` и `mcp_config`;
    - запускать зависимую проверку `openviking_observer` сразу после завершения `control_plane` и `auth` (если обе не `fail` и `actor != nil`), параллельно с остальными локальными/сокетными/git проверками и без повторного чтения `credentials.json`/`.env`;
    - собирать итоговый срез `DoctorReport.Checks` в строго детерминированном каноническом порядке без гонок данных.
- `internal/ctxclient/auth_doctor_test.go` и `cmd/ctx/auth_doctor_test.go`:
  - Добавить герметичные автоматизированные тесты для consumer-репозиториев (Go и non-Go, включая Go-модуль с зависимостью `require`), репозитория исходников `ctx` (из корня и подкаталога), параллельного ускорения проверок, детерминированного порядка отчета, пропуска `openviking_observer` при отказе `control_plane`/`auth` и корректной отмены контекста под `-race`.
  - Актуализировать существующие тестовые фикстуры устаревшего бинарника в `internal/ctxclient/auth_doctor_test.go`, чтобы они явно моделировали репозиторий исходников `ctx` (`go.mod` + `cmd/ctx/main.go`).

## Boundaries & Constraints

- Чистый Go 1.26+, единый `go.mod`, без добавления новых внешних зависимостей (только стандартная библиотека `sync`).
- Сохраняется архитектура двух бинарников (`cmd/ctx`, `cmd/ctx-serve`) и бюджет `<25 ms` для `ctx hook`.
- Изменение затрагивает компонент C3 `ctxclient` (`internal/ctxclient`) и CLI-тесты компонента `cmd-ctx` (`cmd/ctx`) в `openspec/architecture.yaml`; HTTP/Huma API, MCP, схема PostgreSQL и граница OpenViking AGPL-3.0 не изменяются.
- `RunDoctor` остается строго read-only (не создает и не модифицирует файлы в `stateDir` и целевом репозитории) и никогда не включает сырые токены или учетные данные в `DoctorReport`.
- Все git-операции выполняются нативным бинарником `git` через `os/exec` с явными срезами аргументов и таймаутом контекста (без shell-интерполяции и без `go-git`).

## Non-Goals

- Изменение режима `ctx doctor --brownfield` (`internal/ctxclient/doctor_brownfield.go`) и процедур автоисправления `ctx doctor --fix` (`cmd/ctx/auth_doctor.go`).
- Изменение JSON-схемы `DoctorReport` / `DoctorCheck` или добавление новых CLI-флагов в `ctx doctor`.
- Перенос или переработка best-effort проверки версии сервера `CheckServerVersion` в `cmd/ctx/auth_doctor.go`.

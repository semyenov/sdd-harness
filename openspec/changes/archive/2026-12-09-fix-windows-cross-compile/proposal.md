# Proposal: Исправление кросс-компиляции `GOOS=windows` (`fix-windows-cross-compile`)

## Why

При выполнении `make release` сборка `GOOS=windows GOARCH=amd64 go build ./cmd/ctx` падает с ошибками компиляции:
- `internal/harness/evidence.go:40`: `syscall.O_NOFOLLOW` и `syscall.O_NONBLOCK` отсутствуют в пакете `syscall` на Windows;
- `internal/harness/recovery_cursor.go:96`, `internal/ctxclient/credentials.go:275`, `internal/ctxclient/config.go:367`: `github.com/google/renameio/v2` не компилируется под `windows` (`//go:build !windows`).

## What Changes

1. В `internal/harness/` вынести платформенные хелперы `openEvidenceFlags()` и `atomicWriteFile(path, data, perm)` в `platform_unix.go` (`//go:build !windows`, сохраняя `syscall.O_NOFOLLOW|syscall.O_NONBLOCK` и `renameio.WriteFile`) и `platform_windows.go` (`//go:build windows`, `os.O_RDONLY` и запись через временный файл + `Sync` + `Rename`).
2. В `internal/ctxclient/` вынести `atomicWriteFile(path, data, perm)` в `atomic_unix.go` (`//go:build !windows`, `renameio.WriteFile`) и `atomic_windows.go` (`//go:build windows`, временный файл + `Sync` + `Rename`), перевести `credentials.go` и `config.go` на этот хелпер.
3. Проверить кросс-компиляцию `GOOS=windows GOARCH=amd64 go build ./cmd/ctx` и прогнать `make check` + `ctx agent arch check`.

## Boundaries & Constraints

- **Always:**
  - На Unix (`darwin`/`linux`) поведение 100% идентично текущему (`O_NOFOLLOW|O_NONBLOCK` и `renameio.WriteFile`).
  - Проверять реальную сборку `CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./cmd/ctx`.
- **Ask First:**
  - Если потребуются изменения публичных API или новых зависимостей в `go.mod`.
- **Never:**
  - Не ослаблять защиту от симлинков (`O_NOFOLLOW`) на Unix-платформах.

## Non-Goals

- Поддержка запуска `ctx-serve` на Windows (только клиентский `cmd/ctx`, собираемый в `make release`).

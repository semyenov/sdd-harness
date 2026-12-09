# Design: Исправление кросс-компиляции `GOOS=windows` (`fix-windows-cross-compile`)

## Architecture

Платформенная изоляция через стандартные Go build tags (`//go:build !windows` и `//go:build windows`):
1. `internal/harness/platform_unix.go` (`//go:build !windows`):
   - `openEvidenceFlags() int` -> `os.O_RDONLY | syscall.O_NOFOLLOW | syscall.O_NONBLOCK`
   - `atomicWriteFile(path string, data []byte, perm os.FileMode) error` -> `renameio.WriteFile(path, data, perm)`
2. `internal/harness/platform_windows.go` (`//go:build windows`):
   - `openEvidenceFlags() int` -> `os.O_RDONLY` (предпроверка `os.Lstat` в `evidence.go` уже отсекает симлинки и не-обычные файлы)
   - `atomicWriteFile(path string, data []byte, perm os.FileMode) error` -> `os.CreateTemp(filepath.Dir(path), ".tmp-*")` -> `Write` -> `Sync` -> `Close` -> `os.Rename`
3. `internal/ctxclient/atomic_unix.go` (`//go:build !windows`) и `internal/ctxclient/atomic_windows.go` (`//go:build windows`):
   - аналогичный `atomicWriteFile` для `credentials.go` и `config.go`.

## Code Map

- `internal/harness/platform_unix.go` -- Unix-реализация `openEvidenceFlags` и `atomicWriteFile`.
- `internal/harness/platform_windows.go` -- Windows-реализация `openEvidenceFlags` и `atomicWriteFile`.
- `internal/harness/evidence.go` -- использование `openEvidenceFlags()`.
- `internal/harness/recovery_cursor.go` -- использование `atomicWriteFile()`.
- `internal/ctxclient/atomic_unix.go` -- Unix-реализация `atomicWriteFile`.
- `internal/ctxclient/atomic_windows.go` -- Windows-реализация `atomicWriteFile`.
- `internal/ctxclient/credentials.go`, `internal/ctxclient/config.go` -- использование `atomicWriteFile()`.

## Spec Change Log

<!-- Append-only -->

## Review Triage Log

- 2026-12-09 (pass 1, self-review): `intent_gap=0`, `bad_spec=0`, `patch=0`, `defer=0`, `reject=0`. Кросс-компиляция `CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./cmd/ctx` прошла успешно, поведение на Unix не изменилось.

## Verification Strategy

- `CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./cmd/ctx`
- `go vet ./...` и `go test -race ./internal/harness/... ./internal/ctxclient/...`
- `ctx agent spec validate --dir . --change fix-windows-cross-compile`
- `ctx agent arch check --dir .`

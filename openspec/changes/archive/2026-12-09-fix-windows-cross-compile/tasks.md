# Tasks: Исправление кросс-компиляции `GOOS=windows` (`fix-windows-cross-compile`)

- [x] 1. Добавить `internal/harness/platform_unix.go` и `internal/harness/platform_windows.go` и перевести `evidence.go` и `recovery_cursor.go` на `openEvidenceFlags()` и `atomicWriteFile()`.
- [x] 2. Добавить `internal/ctxclient/atomic_unix.go` и `internal/ctxclient/atomic_windows.go` и перевести `credentials.go` и `config.go` на `atomicWriteFile()`.
- [x] 3. Проверить сборку `CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./cmd/ctx`, `go vet ./...`, `go test -race ./internal/harness/... ./internal/ctxclient/...`, `ctx agent spec validate` и `ctx agent arch check`.

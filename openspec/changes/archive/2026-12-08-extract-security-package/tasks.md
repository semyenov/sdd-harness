# Tasks: extract-security-package

- [x] 1. Создать `internal/security/redact.go`, `internal/security/markdown_toc.go` и `internal/security/redact_test.go`; оставить совместимые алиасы в `internal/harness/redact.go` и `internal/harness/context_writer.go`
- [x] 2. Перевести `cmd/control-plane`, `internal/api`, `internal/jobs`, `internal/mcp`, `internal/sources/git` и `internal/sources/confluence` на `internal/security` вместо `internal/harness`
- [x] 3. Проверить граф импортов (отсутствие `internal/harness` в серверных пакетах), прогнать `go build ./...`, `go vet ./...`, `go test -race` и `ctx agent spec validate`

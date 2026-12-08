# Design: Вынос `internal/security`

## Architecture

- `internal/security` зависит только от стандартной библиотеки Go, `gitleaks/v8/detect` и `internal/contracts` (для `contracts.TOCEntry`).
- `internal/harness` импортирует `internal/security` и реэкспортирует `type Scanner = security.Scanner`, `NewScanner()` и `ExtractMarkdownTOC(...)` для нулевого влияния на существующий код `harness`.
- `cmd/control-plane`, `internal/api`, `internal/jobs`, `internal/mcp`, `internal/sources/git`, `internal/sources/confluence` импортируют `internal/security` вместо `internal/harness`.

## Code Map

- `internal/security/redact.go` — перенесенный `Scanner` и `NewScanner`.
- `internal/security/markdown_toc.go` — перенесенный `ExtractMarkdownTOC`.
- `internal/security/redact_test.go` — тесты сканера и TOC.
- `internal/harness/redact.go`, `internal/harness/context_writer.go` — тонкие алиасы/делегаты в `internal/security`.
- `cmd/control-plane/`, `internal/api/`, `internal/jobs/`, `internal/mcp/`, `internal/sources/` — замена `harness.Scanner` / `harness.NewScanner` / `harness.ExtractMarkdownTOC` на `security.*`.

## Spec Change Log
<!-- Append-only -->

## Review Triage Log
<!-- Append-only -->

## Verification Strategy

- Проверка графа зависимостей: `go list -f '{{.Imports}}' ./cmd/control-plane ./internal/api ./internal/jobs ./internal/mcp ./internal/sources/...` не содержит `internal/harness`.
- `go build ./...`, `go vet ./...`, `go test -race ./internal/security/... ./internal/harness/... ./internal/api/... ./internal/jobs/... ./internal/mcp/... ./internal/sources/...`.
- `ctx agent spec validate --dir <wt> --change extract-security-package`.

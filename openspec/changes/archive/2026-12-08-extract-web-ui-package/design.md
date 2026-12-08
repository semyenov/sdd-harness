# Design: Вынос `internal/web` (Markdown + статика UI)

## Architecture

- `internal/web` зависит только от stdlib Go, `github.com/go-chi/chi/v5`, `github.com/yuin/goldmark` и `github.com/alecthomas/chroma/v2` (все уже direct в `go.mod`).
- `internal/web/assets.go` принимает `embed.FS` (или `fs.ReadFileFS`) для построения `AssetRegistry` с SHA-256 хешами и `ETag`, поэтому `templates/` в `internal/api` пока остается на месте без дублирования бинарных ассетов.
- `internal/api/markdown_render.go` и `internal/api/ui_assets.go` делегируют в `internal/web`.

## Code Map

- `internal/web/markdown.go` — `TOCHeading`, `RenderMarkdown`, `RenderEditorialMarkdown`.
- `internal/web/assets.go` — `Asset`, `AssetRegistry`, `NewAssetRegistry`, `RegisterAssetRoutes`.
- `internal/web/web_test.go` — тесты Markdown и статики.
- `internal/api/markdown_render.go`, `internal/api/ui_assets.go` — тонкие делегаты в `internal/web`.

## Spec Change Log
<!-- Append-only -->

## Review Triage Log
<!-- Append-only -->

## Verification Strategy

- `go build ./...`, `go vet ./...`
- `go test -race ./internal/web/... ./internal/api/...`
- `ctx agent spec validate --dir <wt> --change extract-web-ui-package`

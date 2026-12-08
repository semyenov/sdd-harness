# Design: `fix-arch-root-and-ui-polish`

## Architecture

1. **`internal/openspec/arch_fitness.go`**:
   - В цикле `stdlib_only` (`for _, dep := range deps`): если `dep.Standard` или `dep.ImportPath == modPath` (если `pkgToComp[dep.ImportPath].ID == compID`) — пропускаем как собственный пакет.
2. **`internal/api/templates/styles.css`**:
   - `.tg-doc-tabs`: `flex-wrap: nowrap; overflow-x: auto; scrollbar-width: none;` + `.tg-doc-tabs::-webkit-scrollbar { display: none; }` + `.tg-doc-tab { white-space: nowrap; flex-shrink: 0; }`.
   - `.tg-topnav`: `width: 100%; box-sizing: border-box; overflow: hidden;` — гарантирует, что `.tg-topnav-right` (`Переход Ctrl+K`, `Team Admin`) всегда помещается в ширину viewport, а при нехватке места сжимается/скроллится только `.tg-topnav-links`.

## Verification Strategy

- `go test -race -count=1 ./internal/openspec/...`
- `go test -count=1 -run "TestTopNavSingleRow|TestDocTabsSingleRow|TestDecisionFlow" ./internal/api/...`
- `go build ./... && go vet ./...`

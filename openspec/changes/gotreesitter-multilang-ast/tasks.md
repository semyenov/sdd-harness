# Tasks: Pure-Go Tree-sitter (gotreesitter) для многоязычного AST-анализа

- [ ] 1. Добавить зависимость `github.com/odvcencio/gotreesitter` в `go.mod` и проверить лицензии подключаемых грамматик (строгий MIT/permissive профиль, без copyleft).
- [ ] 2. Расширить `SymbolEntry` и `PackageSymbolIndex` в `internal/openspec/discover_ast.go` обратно совместимыми полями `Language` и `Imports`, ввести единый фасад `symbolCollector`.
- [ ] 3. Реализовать `internal/openspec/discover_ast_treesitter.go` с ленивой инициализацией (`sync.Once`), лимитом `maxASTFileBytes` и экстракторами для Java, TypeScript/TSX, JavaScript/JSX, Python, Kotlin и Rust.
- [ ] 4. Интегрировать `symbolCollector` в `DiscoverRepository` и обновить `FormatDiscoverMarkdown` в `internal/openspec/discover.go` (сохраняя совместимость существующего формата для Go).
- [ ] 5. Написать модульные тесты в `internal/openspec/discover_ast_treesitter_test.go` на все поддерживаемые языки, полиглот-репозиторий, лимиты размера/количества, `.ctxignore`, graceful degradation при синтаксических ошибках и MIT-профиль реестра.
- [ ] 6. Проверить сборку `CGO_ENABLED=0 go build ./cmd/ctx`, измерить прирост размера бинарника и прогнать `make check` и `ctx agent arch check --dir .`.

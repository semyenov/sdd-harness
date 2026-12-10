# Proposal: Pure-Go Tree-sitter (gotreesitter) для многоязычного AST-анализа

## Проблема

Сейчас структурный AST-анализ в `ctx agent discover` (`internal/openspec/discover.go`, `internal/openspec/discover_ast.go`) работает исключительно для Go-файлов через стандартную библиотеку `go/ast`. Для репозиториев на Java, TypeScript/JavaScript, Python, Kotlin, Rust и полиглот-репозиториев:
- поле `DiscoverReport.SymbolGraph` остается пустым (или содержит только Go-часть);
- brownfield discovery и C1/C2/C3-анализ (`openspec/architecture.yaml`, `ctx agent repo graph`, `ctx agent arch check`) не получают карту публичных символов и локальных импортов для не-Go модулей;
- при этом архитектурный инвариант `sdd-harness` запрещает CGO, внешние рантаймы (Node.js/Python) и добавление сторонних CLI-утилит в клиентский бинарник `cmd/ctx`.

## Цель

Внедрить в `internal/openspec` универсальный многоязычный AST-экстрактор на базе pure-Go библиотеки `github.com/odvcencio/gotreesitter` поверх существующего Go `go/ast` коллектора, чтобы:
1. `ctx agent discover` строил детерминированный `SymbolGraph` (экспортируемые/публичные символы и нормализованные зависимости) для Java, TypeScript/JavaScript, Python, Kotlin и Rust наравне с Go.
2. Данные AST-графа были пригодны для интеграции с RepoGraph и последующего расширения C3-проверок (`arch_fitness.go`) на не-Go стеки.
3. Сохранялись все инварианты проекта: чистый Go (`CGO_ENABLED=0`), строгий MIT/permissive лицензионный профиль без copyleft-грамматик, предсказуемый размер бинарника `cmd/ctx`, высокая производительность и полная универсальность без хардкода под конкретные проекты.

## Не входит в объем (Out of Scope)

- Замена `go/ast` для Go-файлов (Go продолжает разбираться через `go/parser` и `go/ast`).
- Полноценный type-checker или резолвер внешних пакетов (Maven/npm/pip/Cargo) для не-Go языков.
- Изменение `C3StatusSkippedNonGo` на жесткий блокирующий режим в `CheckArchitecture` в рамках этой итерации (в этой задаче закладывается только слой извлечения символов/импортов и его отображение в `DiscoverReport` / RepoGraph-совместимом формате).
- Подключение грамматик с copyleft-лицензиями (GPL, LGPL, AGPL, MPL с несовместимыми условиями).

## Критерии успеха

- `ctx agent discover` извлекает символы (`class`, `interface`, `struct`, `enum`, `trait`, `type`, `func`) и импорты для Java, TypeScript/TSX, JavaScript/JSX, Python, Kotlin и Rust.
- `CGO_ENABLED=0 go build ./cmd/ctx` и `go test -race ./...` проходят без CGO и без внешних зависимостей.
- Подключенные грамматики проходят проверку лицензий (только MIT / Apache-2.0 / BSD).
- Существующие тесты `TestDiscoverRepository_GoASTSymbolGraph`, `TestDiscoverRepository_GoASTSymbolGraphLimits` и `.ctxignore` полностью сохраняют обратную совместимость.

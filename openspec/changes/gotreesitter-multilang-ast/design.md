# Design: Pure-Go Tree-sitter (gotreesitter) для многоязычного AST-анализа

## 1. Архитектурные инварианты

- **Чистый Go без CGO:** используется `github.com/odvcencio/gotreesitter` — pure-Go реализация Tree-sitter, компилируемая при `CGO_ENABLED=0` в единый бинарник `cmd/ctx` без C-компилятора, `libtree-sitter` и внешних рантаймов.
- **Строгий MIT-профиль грамматик:** подключаются только грамматики с пермиссивными лицензиями (MIT / Apache-2.0 / BSD). Любые copyleft-грамматики (GPL/LGPL/AGPL) исключаются на уровне явного allowlist-реестра языков и проверяются тестом/лицензионным аудитом.
- **Универсальность:** экстрактор оперирует исключительно синтаксическими узлами AST (декларации типов, классов, интерфейсов, функций, импортов) без привязки к конкретным фреймворкам, именам пакетов или бизнес-доменам.
- **Приоритет `go/ast` для Go:** файлы `.go` продолжают обрабатываться существующим `goASTCollector` (`internal/openspec/discover_ast.go`) для сохранения нулевого оверхеда и 100% точности экспортируемости Go-идентификаторов.

## 2. Модель данных и обратная совместимость

Существующие структуры в `internal/openspec/discover_ast.go` расширяются обратно совместимо (`omitempty`):

```go
type SymbolEntry struct {
    Name string `json:"name"`
    Kind string `json:"kind"` // interface | struct | class | trait | enum | type | func
}

type PackageSymbolIndex struct {
    Package  string        `json:"package"`
    Dir      string        `json:"dir"`
    Language string        `json:"language,omitempty"` // go | java | typescript | javascript | python | kotlin | rust
    Symbols  []SymbolEntry `json:"symbols"`
    Imports  []string      `json:"imports,omitempty"`
}
```

- Для Go-пакетов `Package`, `Dir`, `Symbols` заполняются идентично текущей реализации, `Language` устанавливается в `"go"`.
- Для не-Go директорий `Dir` — относительный slash-путь директории, `Package` — имя пакета/модуля (из `package ...` для Java/Kotlin или базовое имя директории для TS/JS/Python/Rust), `Symbols` — отсортированный дедуплицированный список публичных символов, `Imports` — дедуплицированный отсортированный список импортируемых модулей/путей (с ограничением лимита).
- В `FormatDiscoverMarkdown` секция `## Go AST Symbol Graph` обобщается в `## AST Symbol Graph` (с указанием языка, если он задан), сохраняя компактность вывода.

## 3. Архитектура многоязычного экстрактора

В `internal/openspec/` выделяется модульная подсистема:

1. **`SymbolCollector` (единый фасад в `discover_ast.go`):**
   - Принимает `(absPath, relPath, lang string)` во время обхода `DiscoverRepository`.
   - Пропускает тестовые файлы (`isTestFilename`), секреты (`isSecretFilename`) и пути из `.ctxignore` (фильтрация уже выполняется в `DiscoverRepository` до вызова коллектора).
   - Маршрутизирует `lang == "go"` в `goASTCollector`, а поддерживаемые не-Go языки — в `treeSitterCollector`.
2. **`treeSitterCollector` (`discover_ast_treesitter.go`):**
   - Содержит реестр поддерживаемых языков (явный MIT-allowlist):
     - `java` (`.java`)
     - `typescript` (`.ts`, `.tsx`)
     - `javascript` (`.js`, `.jsx`, `.mjs`, `.cjs`)
     - `python` (`.py`)
     - `kotlin` (`.kt`, `.kts`)
     - `rust` (`.rs`)
   - Каждый язык описывается структурой `langSpec`:
     - ленивая инициализация грамматики (`sync.Once`) — парсер и грамматика для языка загружаются в память только если в репозитории реально встретился файл этого языка;
     - функция извлечения символов и импортов из корневого узла `*gotreesitter.Node`.
   - Повторно использует пул/экземпляр парсера на язык в рамках одного вызова `DiscoverRepository` (один обход `WalkDir` — последовательный, без лишних аллокаций).

## 4. Правила извлечения символов и импортов по языкам

Приоритет видов символов (`symbolKindPriority`) для детерминированной сортировки и усечения до `maxASTSymbolsPerPackage`:
`interface` / `trait` (0) -> `class` / `struct` (1) -> `enum` / `type` (2) -> `func` (3).

- **Java:** `public` классы (`class_declaration`), интерфейсы (`interface_declaration`), рекорды (`record_declaration`), перечисления (`enum_declaration`); `package_declaration` -> `Package`; `import_declaration` -> `Imports`.
- **TypeScript / JavaScript:** экспортируемые (`export_statement`) интерфейсы, типы (`type_alias_declaration`), классы, функции (`function_declaration`), `enum_declaration`; `import_statement` / `require(...)` -> `Imports`.
- **Python:** верхнеуровневые классы (`class_definition`) и функции (`function_definition`), имена которых не начинаются с `_`; `import_statement` / `import_from_statement` -> `Imports`.
- **Kotlin:** публичные (без `private`/`internal`) `class_declaration`, `object_declaration`, `interface`, верхнеуровневые `function_declaration`; `package_header` -> `Package`; `import_header` -> `Imports`.
- **Rust:** узлы с `visibility_modifier` (`pub`): `trait_item`, `struct_item`, `enum_item`, `type_item`, `function_item`; `use_declaration` -> `Imports`.

Ошибки парсинга (битый синтаксис, неподдерживаемый диалект, превышение лимита размера файла) обрабатываются в режиме **graceful degradation**: файл пропускается без паники и без прерывания `DiscoverRepository`.

## 5. Контроль размера бинарника и производительности

- **Выборочное подключение грамматик:** импортируются только конкретные пакеты грамматик из MIT-профиля (6 языков), без загрузки всего каталога из 100+ грамматик `gotreesitter`. Это ограничивает прирост размера бинарника `cmd/ctx` и время компиляции.
- **Ленивая инициализация (`sync.Once`):** в Go-репозитории (как сам `sdd-harness`) ни одна Tree-sitter грамматика не инициализируется в рантайме — нулевой оверхед на старте и при сканировании.
- **Лимиты безопасности и памяти:**
  - `maxASTFileBytes = 512 * 1024` (файлы больше 512 КБ пропускаются, чтобы не тратить CPU/RAM на минифицированные бандлы и автогенеренный код);
  - сохраняются лимиты отчета: `maxASTPackagesInReport = 25`, `maxASTSymbolsPerPackage = 15`, `maxASTImportsPerPackage = 25`;
  - соблюдение `ctx.Err()` на уровне обхода `DiscoverRepository`.
- **Интеграция с RepoGraph:** структурированные `PackageSymbolIndex` (с `Language`, `Symbols`, `Imports`) сериализуются в JSON-выводе `ctx agent discover --json`, что позволяет RepoGraph и будущим C3-анализаторам строить межузловые графы зависимостей без повторного парсинга исходников.

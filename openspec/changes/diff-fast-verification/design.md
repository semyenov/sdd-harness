# Design: Differential Fast Verification (Changed Go Packages Resolver)

## API

```go
package openspec

// ResolveChangedGoPackages maps repository-relative changed file paths to a
// sorted, deduplicated list of Go package patterns for differential testing.
func ResolveChangedGoPackages(changedFiles []string) []string
```

## Алгоритм

1. Каждый входной путь нормализуется: обрезаются пробелы, `\` заменяется на `/`, применяется `path.Clean`, удаляются ведущие `./` и `/`. Пустые пути и `.` пропускаются.
2. Проверка триггеров полного прогона (приоритет над любыми другими файлами):
   - `go.mod`
   - `go.sum`
   - `internal/contracts` или любой путь с префиксом `internal/contracts/`
   При совпадении немедленно возвращается `[]string{"./..."}`.
3. Фильтрация документационных и не-Go путей:
   - пути в `docs/`, `openspec/` и `README.md` (а также любые файлы без суффикса `.go`) игнорируются.
4. Для каждого оставшегося `.go`-файла вычисляется директория пакета через `path.Dir(cleanPath)`:
   - если директория `.`, добавляется `"."`;
   - иначе добавляется `"./" + dir`.
5. Уникальные пакеты сортируются лексикографически и возвращаются. Если пакетов нет, возвращается пустой срез `[]string{}`.

## Инварианты

- Чистая функция без I/O, сетевых вызовов и запуска внешних процессов.
- Детерминированный порядок результата независимо от порядка входных файлов и наличия дубликатов.

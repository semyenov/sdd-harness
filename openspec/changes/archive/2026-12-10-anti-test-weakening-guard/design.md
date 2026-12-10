# Design: Anti-Test-Weakening Guard (Go AST)

## Архитектура

Анализатор реализуется в `internal/openspec/test_weakening_guard.go` исключительно на стандартной библиотеке Go (`go/ast`, `go/parser`, `go/token`, `sort`, `strings`, `fmt`).

## Публичный API

```go
type TestWeakeningKind string

const (
    TestWeakeningSkipped           TestWeakeningKind = "test_skipped"
    TestWeakeningDeleted           TestWeakeningKind = "test_deleted"
    TestWeakeningAssertionsReduced TestWeakeningKind = "assertions_reduced"
)

type TestWeakeningFinding struct {
    Kind             TestWeakeningKind `json:"kind"`
    File             string            `json:"file"`
    TestName         string            `json:"test_name"`
    Line             int               `json:"line,omitempty"`
    BeforeAssertions int               `json:"before_assertions,omitempty"`
    AfterAssertions  int               `json:"after_assertions,omitempty"`
    Message          string            `json:"message"`
}

func CheckTestWeakening(beforeSrc, afterSrc []byte, filePath string) []TestWeakeningFinding
```

## Алгоритм

1. Если `filePath` задан и не оканчивается на `_test.go`, возвращается `nil`.
2. Если `beforeSrc` пуст (новый тестовый файл), возвращается `nil`.
3. `beforeSrc` парсится через `go/parser.ParseFile`; собирается карта всех top-level функций без ресивера, имя которых начинается с `Test`, с подсчетом:
   - количества вызовов `Skip` / `Skipf` / `SkipNow`;
   - количества проверок (`Fatal`, `Fatalf`, `Error`, `Errorf`, `Fail`, `FailNow` на любом ресивере, а также `assert.*` и `require.*`).
4. Если `afterSrc` пуст, для каждой `Test*`-функции из `beforeSrc` формируется находка `test_deleted`.
5. Иначе `afterSrc` парсится аналогично и для каждой функции из `before`:
   - если функция отсутствует в `after` -> `test_deleted`;
   - если число вызовов `Skip*` в `after` больше, чем в `before` -> `test_skipped`;
   - если `beforeAssertions > 0` и (`afterAssertions == 0` или `afterAssertions*2 <= beforeAssertions`) -> `assertions_reduced`.
6. Результаты сортируются детерминированно по `(TestName, Kind)`.

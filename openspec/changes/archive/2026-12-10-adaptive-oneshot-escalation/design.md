# Design: Авто-эскалация One-Shot -> OpenSpec

## Контракт API

```go
const (
	DefaultOneShotMaxComponents = 2
	ReasonOneShotCriticalPath   = "oneshot_critical_path"
	ReasonOneShotScopeExceeded  = "oneshot_scope_exceeded"
)

type OneShotEscalationResult struct {
	Escalate      bool
	Reason        string
	CriticalPaths []string
	Components    []string
	MaxComponents int
}

func CheckOneShotEscalation(touchedPaths []string, maxComponents int) OneShotEscalationResult
```

## Детерминированная логика

1. **Нормализация путей**: каждый путь нормализуется через `normalizeScopePath` (приведение разделителей к `/`, `path.Clean`, удаление ведущих `./` и `/` и завершающих `/`). Пустые пути игнорируются.
2. **Критические префиксы**: `internal/store`, `internal/store/migrations`, `internal/security`, `internal/harness`. Сопоставление выполняется по границам сегментов через `matchesScopePrefix`, чтобы исключить ложные срабатывания (например, `internal/harness2/file.go` не считается критическим).
3. **Подсчёт верхнеуровневых пакетов**: для каждого нормализованного пути выделяются первые два сегмента, если первый сегмент равен `cmd` или `internal` (например, `internal/cli/run.go` -> `internal/cli`, `cmd/ctx/main.go` -> `cmd/ctx`). Файлы вне `cmd/<x>` и `internal/<x>` (например, `README.md`, `openspec/...`) не увеличивают счётчик компонентов.
4. **Приоритет эскалации**:
   - Если найден хотя бы один критический путь -> `Escalate: true`, `Reason: "oneshot_critical_path"`.
   - Иначе если число уникальных компонентов `> effectiveMax` (где `effectiveMax = DefaultOneShotMaxComponents` при `maxComponents <= 0`) -> `Escalate: true`, `Reason: "oneshot_scope_exceeded"`.
   - Иначе -> `Escalate: false`, `Reason: ""`.
5. **Детерминированность**: списки `CriticalPaths` и `Components` дедуплицируются и сортируются лексикографически.

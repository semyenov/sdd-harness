# Design: C4 Fitness-функции (Agent Legibility) и линтинг AGENTS.md

## Конфигурация в `openspec/architecture.yaml`

В `ArchitectureManifest` добавляется опциональная секция `fitness`:

```yaml
fitness:
  orphan_mode: error         # error (по умолчанию) | warning | off
  max_file_lines: 1200       # порог строк на Go-файл (по умолчанию 1200)
  agents_md_max_lines: 150   # порог строк для AGENTS.md (по умолчанию 150)
  agents_md_max_tokens: 1500 # порог оценочных токенов для AGENTS.md (по умолчанию 1500)
```

Значения по умолчанию применяются при отсутствии поля или нулевом значении, поэтому существующие манифесты `openspec/architecture.yaml` и вычисление `CanonicalArchitectureSHA256` остаются обратно совместимыми.

## Расширение `ArchitectureCheckReport`

В `ArchitectureCheckReport` добавляются поля (с `omitempty`, чтобы не ломать существующие контракты):

- `Warnings []ArchitectureWarning` -- неблокирующие предупреждения фитнес-функций (`rule`, `path`, `package`, `message`).
- `Legibility *LegibilityReport` -- метрики Go AST-подсчета строк (`checked_files`, `max_file_lines`, `threshold_lines`, `oversized_files`).
- `AgentsMD *AgentsMDReport` -- метрики `AGENTS.md` (`present`, `path`, `lines`, `max_lines`, `estimated_tokens`, `max_tokens`, `within_budget`).

## Алгоритмы проверок

1. **No-orphan packages (`cmd/` и `internal/`):**
   - Для каждого Go-пакета проверяется принадлежность ровно одному C3-компоненту.
   - При `orphan_mode == "error"` (по умолчанию) непокрытые и пересекающиеся пакеты попадают в `Violations` (как и раньше).
   - При `orphan_mode == "warning"` для пакетов в `cmd/` и `internal/` формируются предупреждения в `Warnings` без провала `C3Status`.
   - При `orphan_mode == "off"` проверка сиротских пакетов пропускается.

2. **Agent Legibility (Go AST):**
   - Обход `.go`-файлов в `cmd/` и `internal/` (игнорируя скрытые директории, `vendor/`, `testdata/`).
   - Каждый файл разбирается через `go/parser.ParseFile(fset, path, nil, parser.ParseComments)` с `go/token.NewFileSet()`.
   - Количество строк берется детерминированно из `fset.File(file.Pos()).LineCount()`.
   - Если `lines > max_file_lines`, файл добавляется в `Legibility.OversizedFiles` и генерируется предупреждение с `rule: "file_line_budget"`.

3. **`AGENTS.md` diet lint:**
   - Проверяется файл `AGENTS.md` в корне репозитория (запускается для любого стека, если манифест валиден).
   - Подсчет строк: количество переводов строк с учетом непустой последней строки.
   - Оценка токенов: детерминированная формула `ceil(utf8.RuneCountInString(content) / 4)`.
   - При превышении лимита строк добавляется предупреждение `agents_md_line_budget`, при превышении лимита токенов -- `agents_md_token_budget`.

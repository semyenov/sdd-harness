# Proposal: C4 Fitness-функции (Agent Legibility) и линтинг AGENTS.md

## Проблема

Текущая команда `ctx agent arch check` проверяет структурную валидность `openspec/architecture.yaml` и C3-границы импортов Go-пакетов (`forbidden_import`, `stdlib_only`, `uncovered_package`, `overlapping_component`). Однако у нее отсутствуют:

1. Гибкая настройка строгости проверки сиротских пакетов (`cmd/` и `internal/`) для постепенного внедрения C3-покрытия (warning vs error).
2. Детерминированные метрики и бюджеты читаемости кода для AI-агентов (Agent Legibility): контроль длины Go-файлов через Go AST (`go/parser` + `go/token`) с настраиваемым порогом строк.
3. Автоматический диетический линтинг `AGENTS.md` (бюджет строк и оценочных токенов), предотвращающий разрастание системного контекста, который загружается на каждый ход агента.

## Решение

Расширить `openspec/architecture.yaml` (опциональный блок `fitness`) и `internal/openspec/` (`CheckArchitecture` / `fitness_check.go`):

- **No-orphan packages (`cmd/` и `internal/`):** настраиваемый режим (`error` по умолчанию для обратной совместимости, либо `warning` / `off`) с явным отражением результатов в `ArchitectureCheckReport`.
- **Agent Legibility budgets:** детерминированный Go AST-счетчик строк на `.go`-файл в `cmd/` и `internal/` с порогом по умолчанию `1200` строк (настраивается в `fitness.max_file_lines`) и предупреждениями `file_line_budget` в отчете.
- **`AGENTS.md` diet lint:** проверка `AGENTS.md` в корне репозитория на бюджет строк (`<= 150`) и оценочных токенов (`<= 1500`, настраивается в `fitness.agents_md_max_lines` / `fitness.agents_md_max_tokens`) с предупреждениями `agents_md_line_budget` и `agents_md_token_budget` в отчете.

## Вне скоупа

- Автоматический рефакторинг или разбиение длинных файлов.
- Подсчет токенов через внешние LLM-токенизаторы (используется детерминированная эвристика на чистом Go).

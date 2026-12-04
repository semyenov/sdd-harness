# Proposal: russian-localization

## Зачем это нужно

Часть интерфейса OpenTUI и документации уже написана на русском языке, тогда как основная документация (`README.md`, `AGENTS.md`, `.agents/skills/`), спецификации OpenSpec (`openspec/specs/`, `openspec/changes/archive/`, `openspec/config.yaml`), Go-интерфейс `ctx tui` (`internal/tui/workbench/`), пользовательский вывод CLI (`cmd/ctx/`, `internal/ctxclient/`), оставшиеся английские строки в `ui/opentui/` и комментарии в исходном коде остаются на английском. Это создает неоднородный пользовательский и разработческий опыт.

## Область изменений

1. **Документация проекта:** перевод `README.md`, `AGENTS.md`, `.agents/skills/*/SKILL.md` на русский язык.
2. **Спецификации и архивы OpenSpec:** перевод `openspec/config.yaml`, всех базовых спецификаций `openspec/specs/*/spec.md` и архивных изменений `openspec/changes/archive/` с сохранением структурных ключевых слов OpenSpec (`## ADDED/MODIFIED/REMOVED Requirements`, `### Requirement:`, `#### Scenario:`, `GIVEN`, `WHEN`, `THEN`, `SHALL`, `MUST`, `SHOULD`, `MAY`).
3. **Пользовательский интерфейс TUI и CLI:**
   - Завершение перевода пользовательских строк OpenTUI (`ui/opentui/src/`).
   - Перевод пользовательского интерфейса Go TUI (`internal/tui/workbench/`) и пользовательских текстов/подсказок CLI (`cmd/ctx/`, `internal/ctxclient/workflow.go`, `internal/workspacebridge/`).
4. **Комментарии и docstrings в коде:** перевод комментариев в Go (`cmd/`, `internal/`, исключая сгенерированные файлы `internal/store/dbgen/`) и TypeScript (`ui/opentui/src/`).

## Что не меняется (Non-Goals)

- Технические термины, идентификаторы в коде, имена пакетов, флагов и подкоманд CLI, пути файлов, переменные окружения, названия технологий (Go, PostgreSQL, OpenViking, Huma v2, Bubble Tea, OpenTUI, Docker, River, Git и т.д.) остаются на английском.
- Wire-контракты HTTP API, JSON-поля, значения enum-полей (`spec`, `implement`, `review`, `pending`, `approved`, `rejected`, `ok`), имена MCP-инструментов и протокольные маркеры не изменяются.
- Поведение `cmd/harness-hook` и инвариант использования только стандартной библиотеки Go не нарушаются.
- Архитектура, границы безопасности (fail-closed secret scan, PII redaction, SHA-256 approvals) и семантика git/worktree-операций остаются неизменными.

## Совместимость и статус согласования

- Конфликтующих активных изменений в `openspec/changes/` нет.
- Статус согласования: ожидает подтверждения пользователя и перевода worktree в фазу `implement` перед редактированием файлов вне `openspec/`.

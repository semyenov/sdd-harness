# Design: russian-localization

## Границы локализации

### Что переводится на русский

1. **Документация и правила:**
   - `README.md`, `AGENTS.md`, `.agents/skills/openspec-workflow/SKILL.md`, `.agents/skills/sdd-harness/SKILL.md`, `.agents/skills/sdd-verify/SKILL.md`.
2. **OpenSpec:**
   - `openspec/config.yaml` (текст `context` и `rules`, без изменения YAML-ключей и `schema: spec-driven`).
   - `openspec/specs/*/spec.md` и `openspec/changes/archive/**/*.md`.
   - Сохраняются точные маркеры валидатора `internal/openspec/openspec.go`: заголовки `## Requirements`, `## ADDED Requirements`, `## MODIFIED Requirements`, `## REMOVED Requirements`, `### Requirement:`, `#### Scenario:`, а также RFC 2119 (`SHALL`, `MUST`, `SHOULD`, `MAY`) и ключевые слова сценариев (`GIVEN`, `WHEN`, `THEN`, `AND`).
3. **Пользовательский интерфейс OpenTUI (`ui/opentui/src/`):**
   - Заголовки экранов, подписи кнопок, подсказки горячих клавиш, тексты пустых состояний, статусы и сообщения ошибок для пользователя.
   - Сохраняются слэш-команды (`/spec`, `/checklist`, `/diff`, `/checks`, `/verify`, `/home`, `/materials`, `/reopen`, `/tools`), горячие клавиши и JSON-контракты с `internal/workspacebridge`.
4. **Go TUI и CLI (`internal/tui/workbench/`, `cmd/ctx/`, `internal/ctxclient/workflow.go`, `internal/workspacebridge/`):**
   - Метки UI, описания команд в Command Palette, заголовки панелей, подсказки `--help` в `cmd/ctx`, человекочитаемый вывод `ctx next` / `ctx start` / `ctx status` / `ctx spec` / `ctx proposal` / `ctx worktree` / `ctx sync` / `ctx search`.
   - Машиночитаемый вывод (`--json`, JSON-теги, поля `NextStep.ID`, HTTP API маршруты, коды статусов) остается неизменным.
5. **Комментарии в исходном коде:**
   - Комментарии и doc-комментарии в `cmd/**/*.go`, `internal/**/*.go` (кроме автогенерируемого кода `internal/store/dbgen/*.go`, генерируемого `sqlc`) и `ui/opentui/src/*.ts*`.

### Инварианты и риски

- **Безопасность и логирование:** локализация сообщений об ошибках и UI не должна раскрывать сырые PII, токены, PAT или промпты.
- **Производительность хуков:** `cmd/harness-hook` сохраняет зависимость исключительно от стандартной библиотеки Go (`cmd/harness-hook/stdlib_guard_test.go`).
- **Адаптеры и тесты:** все существующие тесты (`go test -race ./...`, `bun test`) обновляются синхронно с измененными пользовательскими строками, а также добавляются проверки русскоязычного рендеринга для `operator-tui` и `tui-cli`.
- **Пунктуация:** в соответствии с `AGENTS.md` используется обычная клавиатурная пунктуация без декоративных символов и эмодзи.

## План внедрения и отката

1. В фазе `spec` создается изменение `openspec/changes/russian-localization/`, переводятся `openspec/config.yaml`, `openspec/specs/` и `openspec/changes/archive/`, запускается `go run ./cmd/ctx spec validate --dir .`.
2. После утверждения пользователем и перевода worktree в фазу `implement` выполняются переводы документации, скиллов, OpenTUI, Go TUI/CLI и комментариев в коде.
3. Проверяется полная матрица `make check` и `make build`, затем изменение архивируется через `go run ./cmd/ctx spec archive russian-localization --dir .`.
4. Откат выполняется стандартным `git revert` соответствующего коммита без миграций БД или изменения формата данных `.context/`.

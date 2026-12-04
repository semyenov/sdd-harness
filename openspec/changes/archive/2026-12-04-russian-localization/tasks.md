# Tasks: russian-localization

## Фаза spec (OpenSpec)

- [x] Создать `openspec/changes/russian-localization/` (`proposal.md`, `design.md`, `tasks.md`, дельта-спецификации для `operator-tui` и `tui-cli`). Проверка: `go run ./cmd/ctx spec validate --dir .`
- [x] Перевести `openspec/config.yaml` и все базовые спецификации в `openspec/specs/*/spec.md` на русский язык с сохранением структурных ключевых слов OpenSpec. Проверка: `go run ./cmd/ctx spec validate --dir .` и валидация `ValidateSpecMarkdown` для каждого файла.
- [x] Перевести архивные изменения в `openspec/changes/archive/` на русский язык с сохранением структурных ключевых слов OpenSpec и отметок задач. Проверка: валидация OpenSpec-файлов и отсутствие потерь структуры.
- [x] Получить подтверждение пользователя на переход в фазу `implement`.

## Фаза implement (Документация, UI, CLI, комментарии)

- [x] Перевести документацию проекта (`README.md`, `AGENTS.md`, `.agents/skills/*/SKILL.md`) на русский язык. Проверка: ревью ссылок и команд.
- [x] Завершить перевод пользовательского интерфейса и комментариев OpenTUI (`ui/opentui/src/`), обновить тесты `ui/opentui/src/workspace.test.tsx`. Проверка: `make opentui-test`
- [x] Перевести пользовательский интерфейс Go TUI (`internal/tui/workbench/`) и обновить тесты `internal/tui/workbench/*_test.go`, добавив проверку русскоязычных подписей. Проверка: `go test -race ./internal/tui/workbench/...`
- [x] Перевести пользовательские подсказки и текстовый вывод CLI (`cmd/ctx/`, `internal/ctxclient/workflow.go`, `internal/workspacebridge/`), сохранив машиночитаемые JSON-контракты и команды, и обновить тесты. Проверка: `go test -race ./cmd/... ./internal/ctxclient/... ./internal/workspacebridge/...`
- [x] Перевести комментарии и docstrings в остальных Go-файлах `cmd/` и `internal/` (исключая сгенерированные `internal/store/dbgen/`), сохранив stdlib-only инвариант `cmd/harness-hook`. Проверка: `go list -f '{{join .Deps "\n"}}' ./cmd/harness-hook` и `make test`
- [x] Выполнить полную проверку репозитория (`make check`, `make build`) и заархивировать изменение `openspec/changes/russian-localization/`. Проверка: `make check && make build`

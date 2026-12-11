# Tasks: ctx-apply-bundle-and-webui-copy

- [x] 1. Добавить флаги `--bundle` и `--change` в `cmd/ctx/apply_cmd.go` и реализовать безопасный перенос комплектов в `cmd/ctx/apply_bundle.go` (поиск в текущем каталоге и связанных worktrees, маппинг `owned_paths`, fail-closed защита от symlinks и path traversal, `--dry-run`, `--json`, очистка `bundle/` и `apply.sh`).
- [x] 2. Написать герметичные unit-тесты в `cmd/ctx/apply_bundle_test.go`, покрывающие все сценарии `ctx apply --bundle` (включая dry-run, json, несколько комплектов, symlinks и path traversal).
- [x] 3. Обновить `internal/api/templates/ui/00_core.js` (обрезка завершающего `\n` в `[data-copy-code]`) и `internal/api/templates/ui/60_doc_ui.js` (убрать дубль кнопки поверх `.ctx-codeblock`, перевести standalone `<pre>` на `copyText()` с `fallbackCopy`, добавить кнопку копирования в 1 клик для inline CLI-команд `<code>` без `innerHTML`).
- [x] 4. Добавить автоматизированные тесты в `internal/api/copy_commands_ui_test.go` и выполнить полную верификацию (`go test -race`, `go vet`, `ctx agent spec validate`, `ctx agent arch check`) и ревью.

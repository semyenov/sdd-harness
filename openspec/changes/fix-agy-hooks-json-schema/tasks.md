# Tasks: fix-agy-hooks-json-schema

## 1. Генерация `.agents/hooks.json` в `internal/ctxclient`

- [ ] 1.1. Выделить общий конструктор `buildAgyHooksConfig` (или разделить `agyFlatHookEntry` / `agyGroupedHookEntry`) в `internal/ctxclient/init_repo.go` так, чтобы `PreToolUse` и `PostToolUse` генерировались в Grouped-формате (`matcher` + `hooks`), а `SessionStart`, `PreInvocation`, `PostInvocation` (при наличии) и `Stop` -- в Flat-формате без обертки `matcher`/`hooks`.
- [ ] 1.2. Синхронизировать `WriteWorktreeHooks` (`case "agy"`) в `internal/ctxclient/chat.go` с тем же контрактом схемы.
- [ ] 1.3. Обновить `.agents/hooks.json` в репозитории (если файл присутствует) до валидной схемы.

## 2. Автоматизированные тесты схемы `hooks.json`

- [ ] 2.1. Добавить герметичные unit-тесты в `internal/ctxclient/init_repo_test.go` (с `t.TempDir()`), проверяющие:
  - генерацию `PreToolUse` и `PostToolUse` в Grouped-формате (`matcher: "*"`, `hooks: [{type, command, timeout}]`);
  - генерацию `SessionStart`, `PreInvocation` и `Stop` в Flat-формате без ключей `matcher` и `hooks`;
  - автоматическое обновление устаревшего `.agents/hooks.json` (где `SessionStart`/`PreInvocation`/`Stop` были обернуты в `matcher`/`hooks`) при повторном запуске `ctx init`;
  - негативную проверку схемы (отклонение Flat-событий с `matcher`/`hooks` и Grouped-событий без `matcher`/`hooks`).
- [ ] 2.2. Добавить тест для `WriteWorktreeHooks(..., "agy", ...)` с проверкой той же схемы `hooks.json`.

## 3. Верификация

- [ ] 3.1. Запустить `go test -race ./internal/ctxclient/... ./internal/adapters/agy/...`.
- [ ] 3.2. Запустить `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) и `ctx agent arch check --dir .`.

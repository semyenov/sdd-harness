# Tasks: Декомпозиция god-files (>1000 строк) и модуляризация internal/harness

## 1. Модульная сборка ui_enhance.js в чистом Go

- [x] 1.1 Разбить `internal/api/templates/ui_enhance.js` на упорядоченные модули в `internal/api/templates/ui/` (`00_core.js`, `10_cmdk.js`, `20_inbox_triage.js`, `30_sse_refresh.js`, `40_thread_and_toc.js`, `50_annotations.js`, `60_doc_ui.js`, `70_notifications.js`, `99_boot.js`), каждый объемом < 600 строк.
- [x] 1.2 Реализовать детерминированную конкатенацию через `go:embed` в `internal/api/ui_assets.go` и `internal/api/page_templates.go`, удалив старый монолитный `internal/api/templates/ui_enhance.js`.
- [x] 1.3 Обновить тесты в `internal/api/*_test.go`, читавшие `templates/ui_enhance.js` напрямую с диска, на чтение собранного бандла `uiEnhanceJS`, и добавить unit-тест `TestUIEnhanceJSBundleAssembly` (проверка порядка, непустоты, стабильного SHA-256 и отсутствия `innerHTML`).

## 2. Декомпозиция god-files в internal/api

- [x] 2.1 Разделить `internal/api/thread_page.go` на `thread_page.go`, `thread_page_view.go` и `thread_page_timeline.go` (< 600 строк каждый).
- [x] 2.2 Разделить `internal/api/decision_actions.go` на `decision_actions.go`, `decision_routes.go` и `proposals_page.go` (< 600 строк каждый).
- [x] 2.3 Разделить `internal/api/server.go` на `server.go`, `routes_specs.go`, `routes_search.go`, `routes_proposals.go`, `routes_sources.go` и `routes_audit.go` (< 500 строк каждый).

## 3. Декомпозиция internal/contextpack/pack.go

- [x] 3.1 Разделить `internal/contextpack/pack.go` на `pack.go`, `pack_ordering.go` и `pack_arch_l1.go` (< 600 строк каждый).

## 4. Декомпозиция internal/harness/recovery_cursor.go и модуляризация internal/harness

- [x] 4.1 Создать пакет `internal/harness/notice` с чистыми функциями форматирования уведомлений и санитизации токенов и покрыть его unit-тестами.
- [x] 4.2 Создать пакет `internal/harness/cursor` с типами `Checkpoint`, `InstalledSnapshot`, `RecoveryError` и атомарным чтением/записью чекпоинтов, покрыв его unit-тестами.
- [x] 4.3 Разделить `internal/harness/recovery_cursor.go` на `recovery_cursor.go` и `recovery_stream.go` с сохранением алиасов типов и всех методов `*Daemon`.

## 5. Верификация

- [x] 5.1 Проверить через `wc -l`, что среди ручных production-файлов в `cmd/` и `internal/` нет файлов > 1000 строк.
- [x] 5.2 Выполнить `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) и `ctx agent arch check --dir .`.

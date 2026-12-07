# Design: Каноническая сериализация JSON в `store.HashReviewAnnotations`

## Architecture

Функция `store.HashReviewAnnotations(in []ReviewAnnotation) string` является единственным серверным источником канонического SHA-256 для `annotations[]`, используемым в `internal/api/chat_confirmation.go` (проверка подписи `sdd-harness/chat-confirmation/v2` и проверка идемпотентности повторного подтверждения).

Текущая реализация вызывает `json.Marshal(norm)`, где Go по умолчанию экранирует `<`, `>`, `&` как `\u003c`, `\u003e`, `\u0026`. В браузере `JSON.stringify(payload.annotations)` оставляет эти символы без экранирования.

Новая реализация:
1. Выполняет `NormalizeReviewAnnotations(in)`. Если `err != nil || len(norm) == 0`, возвращает `sha256("[]")` (без изменений).
2. Сериализует `norm` в `bytes.Buffer` через `enc := json.NewEncoder(&buf); enc.SetEscapeHTML(false); _ = enc.Encode(norm)`.
3. Удаляет завершающий перевод строки `\n`, добавляемый `Encode` (`bytes.TrimSuffix(buf.Bytes(), []byte("\n"))`).
4. Возвращает `hex.EncodeToString(sha256.Sum256(raw))`.

Поскольку порядок полей структуры `store.ReviewAnnotation` (`file_path`, `line_range`, `requirement_ref`, `comment` с `omitempty`) совпадает с порядком ключей, собираемых в `review_page.html`, сериализованный байтовый поток становится побайтово идентичен `JSON.stringify(payload.annotations)`.

## Code Map

- `internal/store/action_pages.go`: обновить `HashReviewAnnotations` на `json.NewEncoder` с `SetEscapeHTML(false)` и `bytes.TrimSuffix(..., []byte("\n"))`.
- `internal/store/action_pages_test.go` (новый или существующий тест в `internal/store`): unit-тесты `HashReviewAnnotations` для `<`, `>`, `&`, UTF-8/кириллицы, пустого списка и обратной совместимости.
- `internal/api/tiered_gates_test.go`: интеграционный тест `POST /api/v1/tasks/{id}/workflow/decision/confirm` с Ed25519-подписью `v2`, вычисленной от сырого неэкранированного JSON с `<`, `>`, `&` (имитация браузерного `JSON.stringify`), включая проверку идемпотентности и отказа при подмене замечания.

## Spec Change Log

<!-- Append-only engineering spec adjustments -->

## Review Triage Log

- 2026-12-08: blind+edge review pass (self-review on 6-line pure stdlib change): `intent_gap=0, bad_spec=0, patch=0, defer=0, reject=0`; `addressed_findings`: none. Checked `SetEscapeHTML(false)`, trailing `\n` trimming, `nil`/`[]` empty-array fallback, UTF-8/Cyrillic, `<`/`>`/`&` in `comment`/`requirement_ref`/`file_path`, and Ed25519 `v2` replay conflict (409).

## Verification Strategy

1. `go test -race ./internal/store/...` -- проверка канонического хэширования `HashReviewAnnotations` на символах `<`, `>`, `&`, UTF-8 и пустом списке.
2. `go test -race ./internal/api/...` -- проверка `POST /api/v1/tasks/{id}/workflow/decision/confirm` с Ed25519-подписью `v2` по неэкранированному JSON.
3. `go vet ./...` и `ctx agent check --dir <wt>`.
4. `ctx agent spec validate --dir <wt> --change fix-review-annotations-canonical-hash`.

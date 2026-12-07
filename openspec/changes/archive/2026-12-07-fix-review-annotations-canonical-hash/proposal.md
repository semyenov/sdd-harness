# Proposal: Каноническая сериализация JSON без HTML-экранирования в `store.HashReviewAnnotations`

## Why

На странице согласования `/r/{id}` браузер формирует криптографическую Ed25519-подпись `sdd-harness/chat-confirmation/v2` по хэшу массива замечаний, сериализованного через `JSON.stringify(payload.annotations)` (без экранирования символов `<`, `>`, `&`). На сервере `store.HashReviewAnnotations` (`internal/store/action_pages.go:72`) использует `json.Marshal(norm)`, который в стандартной библиотеке Go по умолчанию включает `EscapeHTML=true` и заменяет `<`, `>`, `&` на `\u003c`, `\u003e`, `\u0026`. Поскольку `NormalizeReviewAnnotations` разрешает `<`, `>`, `&` в `comment`, `requirement_ref` и `&` в `file_path`, любое замечание с фрагментом кода или стрелкой (`a -> b`, `x < 10 && y > 0`) вызывает расхождение SHA-256 и отказ проверки подписи `ed25519.Verify` (`ErrWorkflowAuthority`, HTTP 403).

## What Changes

- Перевести `store.HashReviewAnnotations` (`internal/store/action_pages.go`) с `json.Marshal` на `json.NewEncoder` с `SetEscapeHTML(false)` и удалением завершающего `\n` (`bytes.TrimSuffix`), обеспечив побайтовое совпадение канонического JSON с `JSON.stringify` в браузере.
- Добавить автоматические тесты в `internal/store/` и `internal/api/` (`tiered_gates_test.go` / `workflow_decision_test.go`), проверяющие:
  - совпадение `store.HashReviewAnnotations` с неэкранированным JSON для символов `<`, `>`, `&` и кириллицы;
  - сохранение прежнего хэша для замечаний без `<`, `>`, `&` и для пустого списка (`[]`);
  - успешную проверку Ed25519-подписи `v2` через `POST /api/v1/tasks/{id}/workflow/decision/confirm` с замечаниями, содержащими `<`, `>`, `&`, и идемпотентность повторного запроса.

## Boundaries & Constraints

- **Always:**
  - Использовать только стандартную библиотеку Go (`bytes`, `encoding/json`, `crypto/sha256`, `encoding/hex`).
  - Сохранять 100% обратную совместимость хэшей для всех замечаний, не содержащих `<`, `>`, `&`, а также для пустого списка (`sha256("[]")`).
  - Сохранять fail-closed валидацию `NormalizeReviewAnnotations` и сканирование секретов в `validateAndScanAnnotations`.
- **Ask First:**
  - Изменение формата доменной строки подписи (`sdd-harness/chat-confirmation/v2`) или состава полей `ReviewAnnotation`.
- **Never:**
  - Не ослаблять проверку `ed25519.Verify` и не принимать неподписанные `annotations[]`.
  - Не логировать сырые тексты замечаний в логах или `audit_events`.

## Non-Goals

- Изменение UI шаблона `review_page.html` или правил валидации `NormalizeReviewAnnotations`.
- Изменение формата `v1` подписи (без замечаний).

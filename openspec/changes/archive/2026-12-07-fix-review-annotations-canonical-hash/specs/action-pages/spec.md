## ADDED Requirements

### Requirement: Каноническая сериализация JSON без HTML-экранирования в `HashReviewAnnotations`
When `store.HashReviewAnnotations` computes the canonical SHA-256 digest of normalized `ReviewAnnotation` entries for `sdd-harness/chat-confirmation/v2` Ed25519 signature verification, the system SHALL serialize JSON with HTML escaping disabled (`SetEscapeHTML(false)`) and without a trailing newline so that characters `<`, `>`, and `&` match browser `JSON.stringify` byte-for-byte.

#### Scenario: Подпись v2 с символами `<`, `>`, `&` в замечаниях проходит проверку
- **GIVEN** администратор-принимающий подписывает решение на `/r/{id}` с массивом `annotations[]`, где `comment` содержит `a -> b && x < 10` и `requirement_ref` содержит `R1&R2`, а SHA-256 вычислен от неэкранированного JSON (эквивалентно браузерному `JSON.stringify`)
- **WHEN** клиент отправляет `POST /api/v1/tasks/{id}/workflow/decision/confirm` с этой Ed25519-подписью `v2`
- **THEN** `store.HashReviewAnnotations` вычисляет идентичный SHA-256, `ed25519.Verify` принимает подпись, решение записывается с сохраненными `annotations[]`, а повторный запрос с тем же набором замечаний возвращает идемпотентную квитанцию

#### Scenario: Обратная совместимость для пустого списка и замечаний без `<`, `>`, `&`
- **GIVEN** список замечаний пуст (`nil` или `[]`) либо содержит только строки без `<`, `>`, `&`
- **WHEN** вызывается `store.HashReviewAnnotations`
- **THEN** возвращается `sha256("[]")` для пустого списка и побайтово прежний SHA-256 для обычных замечаний

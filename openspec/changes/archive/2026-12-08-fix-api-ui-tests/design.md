# Design: Исправление регрессии композера ответов в `ui_enhance.js` и UI-тестов `internal/api`

## Architecture

1. **`internal/api/templates/ui_enhance.js` (блок thread composer):**
   - Поддерживает состояние `recipientAutoSwitched` и `prevRecipient` для формы `#reply-form` (сбрасывает `recipientAutoSwitched = false` при ручном `change` на `#reply-recipient` и при отправке формы).
   - Обрабатывает клик по `[data-reply-action][data-parent]` (`reply` и `quote`):
     - Заполняет `#reply-parent-id`, сохраняет `prevRecipient` перед автопереключением `#reply-recipient` на `data-author-id` (если опция существует и отличается от текущего значения), устанавливает `recipientAutoSwitched = true` и вызывает `updateThreadDeliveryHint(form)`.
     - Формирует `#reply-parent-text` с учетом `data-author-name` и `data-excerpt`.
     - Вставляет `data-quote` в `#reply-body` строго при `action === "quote"`.
   - При клике на `#reply-parent-clear`: очищает `#reply-parent-id`, скрывает `#reply-parent-banner`, а если `recipientAutoSwitched === true`, восстанавливает `recipientEl.value = prevRecipient`, сбрасывает флаг и вызывает `updateThreadDeliveryHint(form)`.
2. **`internal/api/inbox_triage_test.go`:**
   - Проверяет HTML-разметку `GET /t/{id}` (включая `<script src="` + `uiAssets.uiEnhance.path` + `">`), затем запрашивает `GET <uiAssets.uiEnhance.path>` и проверяет наличие `recipientAutoSwitched`, `prevRecipient` и `[data-reply-action][data-parent]`.
3. **`internal/api/unified_decisions_test.go`:**
   - Выделяет фрагмент тела спецификации между `<div class="tg-spec-body-wrap">` и `<footer class="tg-footer">` и проверяет, что в нем отсутствует дублирующий заголовок `"Capability: action-pages"`, но присутствуют `Requirements` и `Content here.`.

## Code Map

- `internal/api/templates/ui_enhance.js` — восстановление логики `[data-reply-action][data-parent]`, `recipientAutoSwitched`/`prevRecipient` и `data-excerpt`.
- `internal/api/inbox_triage_test.go` — проверка внешнего JS-бандла `uiAssets.uiEnhance.path` в `TestInboxTriageThreadReplyQuoteCancelAndJumpAnchor`.
- `internal/api/unified_decisions_test.go` — таргетированная проверка `.tg-spec-body-wrap` в `TestInboxSQLACLBeforeLimitSearchQAndSpecH1Dedup`.

## Spec Change Log
<!-- Append-only -->

## Review Triage Log
<!-- Append-only -->

## Verification Strategy

- `go test -race ./internal/api/...` (полный пакет без пропусков)
- `go vet ./...`
- `ctx agent spec validate --dir <wt> --change fix-api-ui-tests`

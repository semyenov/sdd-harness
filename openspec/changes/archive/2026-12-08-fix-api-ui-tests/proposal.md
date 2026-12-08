---
wave: 1
depends_on: []
owned_paths:
  - internal/api/templates/ui_enhance.js
  - internal/api/inbox_triage_test.go
  - internal/api/unified_decisions_test.go
---

# Proposal: Исправление регрессии композера ответов в `ui_enhance.js` и двух падающих UI-тестов `internal/api`

## Why

На `main` (`a062884` / `b878b8b`) падают 2 теста в `internal/api`, ломая полный `go test ./...` в `ctx agent check`:
1. `TestInboxTriageThreadReplyQuoteCancelAndJumpAnchor` (`internal/api/inbox_triage_test.go:589`): при слиянии `8c1e184` вынос inline-скрипта треда из `thread.html` в `internal/api/templates/ui_enhance.js` потерял логику из `456d487` (кнопка "Ответить" `.tg-reply-btn[data-reply-action="reply"]` перестала реагировать, отмена `#reply-parent-clear` не восстанавливает `prevRecipient` при `recipientAutoSwitched`, игнорируется `data-excerpt`, цитата добавляется даже на `reply`), а сам тест проверяет JS-маркеры в HTML вместо внешнего бандла `uiAssets.uiEnhance.path`.
2. `TestInboxSQLACLBeforeLimitSearchQAndSpecH1Dedup` (`internal/api/unified_decisions_test.go:302`): после добавления блока `L0/L1` (`<details class="tg-ann-box">`) в `spec_detail.html` (`faca0b4`) `stripDuplicateLeadingH1` продолжает корректно убирать дублирующий `<h1>` из тела спецификации (`.tg-spec-body-wrap`), но тест считает вхождения заголовка по всей HTML-странице целиком.

## What Changes

1. Восстановить в `internal/api/templates/ui_enhance.js` обработку `[data-reply-action][data-parent]` (`reply` и `quote`), сохранение/восстановление `prevRecipient` / `recipientAutoSwitched` при отмене `#reply-parent-clear` (со сбросом при ручной смене `#reply-recipient` или отправке), вывод `data-excerpt` в `#reply-parent-text` и добавление цитаты `data-quote` только при `action === "quote"`.
2. Обновить `TestInboxTriageThreadReplyQuoteCancelAndJumpAnchor` (`internal/api/inbox_triage_test.go`): оставить DOM-проверки на `GET /t/{id}` (включая `<script src="...">` на `uiAssets.uiEnhance.path`) и проверять `recipientAutoSwitched`, `prevRecipient` и `[data-reply-action][data-parent]` в выдаваемом бандле `GET <uiAssets.uiEnhance.path>`.
3. Обновить `TestInboxSQLACLBeforeLimitSearchQAndSpecH1Dedup` (`internal/api/unified_decisions_test.go`): ограничить проверку отсутствия дублирующего `<h1>` телом спецификации внутри `<div class="tg-spec-body-wrap">` (сохранив проверки `Requirements`, `Content here.` и неизменности `storedSame.BodyText`).

## Boundaries & Constraints

- **Always:** чистый Go + встроенный `ui_enhance.js` без новых зависимостей; `go test -race ./internal/api/...` должен проходить полностью.
- **Ask First:** изменение визуальной верстки `thread.html` или `spec_detail.html`.
- **Never:** не отключать и не ослаблять суть проверок (дедупликация H1 в теле спецификации и поведение reply/quote/cancel должны реально проверяться).

## Non-Goals

- Редизайн страниц `/t/{id}` или `/s/{slug}`.

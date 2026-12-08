# Tasks: fix-api-ui-tests

- [x] 1. Восстановить обработку `[data-reply-action][data-parent]`, `recipientAutoSwitched`/`prevRecipient` и `data-excerpt` в `internal/api/templates/ui_enhance.js` и обновить `TestInboxTriageThreadReplyQuoteCancelAndJumpAnchor` в `internal/api/inbox_triage_test.go` для проверки `uiAssets.uiEnhance.path`
- [x] 2. Сузить проверку дедупликации ведущего H1 в `TestInboxSQLACLBeforeLimitSearchQAndSpecH1Dedup` (`internal/api/unified_decisions_test.go`) на блок `.tg-spec-body-wrap`
- [x] 3. Проверить полный `go test -race ./internal/api/...`, `go vet ./...` и `ctx agent spec validate`

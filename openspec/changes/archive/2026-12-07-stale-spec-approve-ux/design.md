# Design: Автозакрытие устаревших `spec_approve` и UX устаревшей ревизии

## Architecture

1. **Автозакрытие при синхронизации Git (`internal/sources/git/sync.go`):**
   После успешного `IngestMaterialTx`, если `res.Spec != nil && !res.Deduplicated`, перебираем открытые `ActionPage` с `Kind: store.ActionPageKindSpecApprove`, `TargetID: res.Spec.Slug`, `Status: store.ActionPageStatusOpen`, `Limit: 20`. Для каждой страницы, у которой `ep.TargetRevision != res.Spec.Revision || ep.TargetSHA256 != res.Spec.CurrentSHA256`, вызываем `repo.CloseActionPage(ctx, ep.ID, "system", fmt.Sprintf("Заменено новой ревизией спецификации (rev %d)", res.Spec.Revision))`.

2. **Проброс `SpecPath` и проверка актуальности в `buildActionPageView` (`internal/api/action_pages.go`, `internal/api/page_templates.go`):**
   - Добавить поле `SpecPath string` в `actionPageView`.
   - При `page.Kind == store.ActionPageKindSpecApprove && strings.TrimSpace(page.TargetID) != ""`:
     - `view.SpecPath = "/s/" + url.PathEscape(page.TargetID)`.
     - Запросить `cur, err := deps.Repo.GetSpecBySlug(ctx, page.TargetID)`. Если `err == nil && cur != nil` и `page.Status == store.ActionPageStatusOpen` и `(cur.Revision != page.TargetRevision || cur.CurrentSHA256 != page.TargetSHA256)`:
       - установить `view.StaleVersion = true`, `view.VersionRef = fmt.Sprintf("rev %d", page.TargetRevision)`, `view.LatestVersion = fmt.Sprintf("rev %d", cur.Revision)`.

3. **Локализация `409 Conflict` на HTML-ответе (`internal/api/action_pages.go`, `internal/api/templates/action_page.html`):**
   - В `handleRespondActionPage`, ветка `ActionPageKindSpecApprove -> "approve"`: если `approveSpecCore` вернул `http.StatusConflict` и `!wantsJSON`, сформировать русскоязычное сообщение: при доступной актуальной спецификации -- `"Спецификация обновилась (эта страница для rev %d, актуальная -- rev %d). Откройте актуальную спецификацию, чтобы утвердить новую ревизию."`, иначе -- `"Ревизия или SHA-256 спецификации устарели. Откройте актуальную спецификацию и повторите согласование."`.
   - В `action_page.html`:
     - В баннере `StaleVersion`, в баннере ошибки `ErrorMessage` (если задан `.SpecPath`), в баннере `Status == "closed"` (если задан `.SpecPath`) и в `.tg-aside-actions` выводить ссылку/кнопку на `{{.SpecPath}}` («Открыть актуальную спецификацию»).

## Code Map

- `internal/sources/git/sync.go`: закрытие устаревших открытых `spec_approve` страниц при обновлении спецификации в `Sync`.
- `internal/api/page_templates.go`: поле `SpecPath string` в `actionPageView`.
- `internal/api/action_pages.go`: заполнение `SpecPath` и `StaleVersion` для `ActionPageKindSpecApprove` в `buildActionPageView`; русскоязычное сообщение об устаревании для `!wantsJSON` в `handleRespondActionPage`.
- `internal/api/templates/action_page.html`: отображение ссылки на `{{.SpecPath}}` в баннерах (`StaleVersion`, `ErrorMessage`, `closed`) и в `.tg-aside-actions`.
- `internal/api/unified_decisions_test.go` и `internal/sources/git/sync_test.go` (или `internal/api/editorial_ui_test.go`): автоматические тесты для всех сценариев OpenSpec.

## Spec Change Log

<!-- Append-only engineering spec adjustments -->

## Review Triage Log

- 2026-12-08: blind+edge review pass (self-review on focused 4-file change): `intent_gap=0, bad_spec=0, patch=0, defer=0, reject=0`; `addressed_findings`: none. Verified `url.PathEscape` for `SpecPath`, fail-closed `409` preservation for JSON API, localized HTML banner, and auto-close on `gitsource.Sync`.

## Verification Strategy

1. `go vet ./...`
2. `go test -race ./internal/sources/git/... ./internal/api/...`
3. `ctx agent spec validate --dir <wt> --change stale-spec-approve-ux`

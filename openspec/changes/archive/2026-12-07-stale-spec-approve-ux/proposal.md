# Proposal: Автозакрытие устаревших `spec_approve` страниц и понятный UX при устаревании ревизии

## Why

Когда спецификация в `main` обновляется (например, после слияния параллельных изменений и `POST /api/v1/sources/sync`), ранее открытая страница утверждения `spec_approve` (`/p/{id}` на старую ревизию) остается в статусе `open` во Входящих и при нажатии «Утвердить спецификацию» показывает пользователю сырую английскую ошибку `spec revision or sha256 mismatch` без пояснения и без прямой ссылки на актуальную страницу `/s/{slug}`.

## What Changes

- **Автоматическое закрытие устаревших `spec_approve` при синхронизации новой ревизии спецификации (`internal/sources/git/sync.go`):** при обновлении спецификации (`res.Spec != nil && !res.Deduplicated`) автоматически закрывать все открытые `ActionPageKindSpecApprove` страницы для этого `TargetID` (`sp.Slug`), у которых `TargetRevision != sp.Revision || TargetSHA256 != sp.CurrentSHA256`, с причиной `"Заменено новой ревизией спецификации (rev <N>)"`.
- **Понятная индикация устаревания и ссылка на `/s/{slug}` на странице `/p/{id}` (`internal/api/action_pages.go`, `internal/api/page_templates.go`, `internal/api/templates/action_page.html`):**
  - Для страниц `ActionPageKindSpecApprove` добавлять `SpecPath = "/s/" + url.PathEscape(page.TargetID)` в `actionPageView` (отображать ссылку в `tg-aside` и в баннере).
  - В `buildActionPageView` сравнивать `page.TargetRevision` / `page.TargetSHA256` с актуальной `GetSpecBySlug(ctx, page.TargetID)`: если страница открыта, но спецификация уже обновилась, устанавливать `StaleVersion = true`, `VersionRef = "rev <old>"`, `LatestVersion = "rev <new>"` и показывать в баннере прямую ссылку на актуальную спецификацию `/s/{slug}`.
  - В `handleRespondActionPage`: при `http.StatusConflict` от `approveSpecCore` для HTML-запросов (`!wantsJSON`) возвращать понятное русскоязычное сообщение об устаревании ревизии/SHA-256 (с номером актуальной ревизии при наличии) и показывать прямую ссылку на `/s/{slug}` вместо сырого `"spec revision or sha256 mismatch"`, сохраняя `"spec revision or sha256 mismatch"` (`409`) для JSON API (`wantsJSON`).

## Boundaries & Constraints

- **Always:**
  - Сохранять fail-closed проверку `expectedSHA` и `expectedRevision` в `store.ApproveSpec` и `approveSpecCore`.
  - Сохранять `409 Conflict` и английский `detail` `"spec revision or sha256 mismatch"` для JSON API (`wantsJSON == true`) для обратной совместимости клиентов и тестов.
  - Чистый Go SSR (`embed.FS`), строгий CSP и `Cache-Control: no-store`.
- **Ask First:**
  - Изменение контракта `store.ApproveSpec` или `POST /api/v1/specs/{slug}/approve`.
- **Never:**
  - Не утверждать устаревшую ревизию спецификации автоматически.
  - Не логировать сырой текст спецификаций или секреты.

## Non-Goals

- Изменение процесса согласования `proposal_approve` или workflow `review_page.html`.
- Автоматическое создание новой `spec_approve` страницы при каждом git sync (новая страница открывается осознанно по клику «Открыть согласование» на `/s/{slug}`).

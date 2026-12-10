# Design: ui-action-and-review-templ-migration

## Architecture Overview

Both `/pages/{id}` and `/reviews/{id}` will be rendered via `renderTempl(w, ctx, status, component)` using `views.BaseLayout`, matching the existing pattern of `/proposals/{id}` (`views.ProposalDetailPage`) and `/specs/{slug}` (`views.SpecDetailPage`).

### 1. Action Page (`internal/api/views/action_page.templ`)

- **Typed Data Model (`views.ActionPageData`)**:
  - Mirrors `actionPageRenderView` / `actionPageView` with explicit typed fields (`Shell views.NavShell`, `TOC []web.TOCHeading`, `DocSections []views.ActionPageDocSection`, `Options []views.ActionPageOption`, `Sources []views.ActionPageSource`, `ResponseAnnotations []views.ReviewAnnotation`, draft/error state, queue navigation, and `LatestOpenPagePath`/`LatestOpenPageTitle`).
  - Pre-sanitized Markdown HTML (`BodyHTML`, `DocIntroHTML`, `DocSections[i].BodyHTML`) is passed as `string` and emitted via `@templ.Raw(...)` (same pattern as `ProposalDetailPageData.BodyHTML` and `SpecDetailPageData.BodyHTML`, produced by `web.RenderEditorialDocument` which strips raw HTML).
- **Layout & Parity**:
  - Wrapped in `views.BaseLayout` with `ActiveNav: "inbox"`, `Title: data.Title + " — CTX"`, and `Shell: &data.Shell`.
  - Preserves 2-column grid (`lg:grid-cols-[minmax(0,1fr)_280px]`), `data-annotatable="true"` on `<article>` when `Status == "open" && CanRespond && AllowComment`, stale version warning banner (`data-latest-action-page`), parent link, `@TOCMobile` / `@TOCDesktop`, multi-section document tabs (`[data-doc-tabs]`, `role="tablist"`, `#tab-all`), `#sources-section`, `#decision-section` (all 4 states: `answered` with `#decision-receipt` and zero `<form>` elements, `closed`, `!CanRespond`, and `open` form with `_csrf`, `page_sha256`, `confirm_l3`, `confirm`/`single`/`multi` modes, and Alpine CSP `x-data="sidebarNav"` structured annotations), hidden `[data-action-dock]`, and sticky right `<aside>` with summary card and `h-8` action links (`data-copy-url`).
  - Reuses `views/ui/badge`, `views/ui/button`, `views/ui/card` where appropriate without breaking existing CSS classes, `data-*` hooks, or accessibility attributes.
- **Handler Integration**:
  - `internal/api/action_pages_ssr.go` (`handleGetActionPageHTML`) and `internal/api/action_pages_respond.go` (validation/stale-SHA error re-render) convert `actionPageRenderView` to `views.ActionPageData` and call `renderTempl(w, req.Context(), status, views.ActionPage(data, uiAssets.viewPaths()))`.

### 2. Review Page (`internal/api/views/review_page.templ`)

- **Typed Data Model (`views.ReviewPageData`)**:
  - Mirrors `reviewPageView` with `Shell views.NavShell`, `Requirements []views.ReviewReqDiff`, `Questions []views.ReviewQuestion`, `Sources []views.ReviewSource`, `RecordedAnnotations []views.ReviewAnnotation`, assignment/submission metadata, queue navigation, and WebCrypto signing parameters (`TaskID`, `Snapshot`, `ReviewerID`, `ReviewerPublicKey`, `CSRFToken`, `CanSign`).
- **Layout & Parity**:
  - Wrapped in `views.BaseLayout` with `ActiveNav: "inbox"`, `Title: data.Title + " — Согласование — CTX"`, and `Shell: &data.Shell`.
  - Preserves `article.ctx-main-col` (`data-annotatable="true"` when `CanSign`), `ErrorMessage` (`role="alert"`), `ClosedReceipt` (`role="status"` with `RecordedAnnotations` and queue links), `ClosedNotice`, `#sec-review-subject` requirement diff cards (`#req-{idx}`, `data-ann-req`, `Prev`/`Text` diff, `Editorial` badge), `#sec-review-questions`, `#sec-review-sources`, assignment/submission card, `#sign-section` (`#key-reg-box`, `#sign-error`, `#sign-receipt` with `data-*` queue attrs, `#ann-box` with `x-data="sidebarNav"` and `data-ann-rows`, `#confirm-btn`), collapsible `RawSnapshotText`, snapshot footer, hidden `[data-action-dock]`, and sticky right `<aside>` (`#browser-key-row`, `#browser-key-copy`, `h-8` links).
- **WebCrypto Signing Script Safety**:
  - When `CanSign` is true, pass `taskID`, `snapshot`, `actorID`, `expectedPub`, and `csrfToken` via `data-*` attributes on `#sign-section` (or a dedicated `<div id="sign-config" hidden ...>`) and read them in the static inline `<script>` block (emitted via `@templ.Raw(...)` without string interpolation of untrusted values). This eliminates any risk of JS/HTML script breakout while remaining 100% compatible with the existing CSP (`script-src 'self' 'unsafe-inline'`) and `ui_review_flow_test.go`.

### 3. Removal of Legacy `html/template` Layer

- Delete `internal/api/templates/action_page.html`, `internal/api/templates/review_page.html`, `internal/api/templates/inbox.html`, and `internal/api/templates/thread.html`.
- Keep `internal/api/templates/` for embedded static assets (`styles.css`, `ui/*.js`, vendored JS libraries, `THIRD_PARTY_LICENSES.txt`) referenced by `templateFS` and `internal/api/ui_assets.go`.
- In `internal/api/page_templates.go`:
  - Remove `html/template` import and all `template.FuncMap` / `*template.Template` variables (`baseTemplateFuncs`, `actionPageTmpl`, `reviewPageTmpl`, `inboxPageTmpl`, `threadPageTmpl`, `mustParseEmbeddedTemplate`).
  - Remove bridge helpers only used by `html/template` (`hubTopNavHTML`, `hubUIFooterHTML`, `renderTOCMobileHTML`, `renderTOCDesktopHTML`, `renderComponentToString`).
  - Retain `templateFS`, `telegraphBaseCSS`, `uiEnhanceJS`, `navShellView`, `buildNavShell*`, `toViewNavShell`, `renderTempl`, `renderLoginPage`, `shortSHA`, `truncateSnippet`, and any remaining non-HTML view structs still referenced by handlers.
- Add an automated regression test verifying that zero `*.html` files exist in `internal/api/templates/` and that `internal/api` does not parse `html/template` files for SSR pages.

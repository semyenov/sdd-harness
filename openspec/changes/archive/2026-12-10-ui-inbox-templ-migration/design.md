# Design: UI Inbox Templ Migration

## Architecture

1. **Typed View Models (`internal/api/views/inbox.templ`)**:
   - `InboxQuickOption`: `ID`, `Label`, `Description`, `Style`
   - `InboxItem`: mirrors all fields rendered per inbox card (identity, type/gate/status metadata, quick-respond options, author/recipient, audience, ref/version, waiting duration, attention reason, repo badge).
   - `InboxPageData`: holds `Shell views.NavShell`, actor/CSRF info, active selection label, scope/gate/query/task filter state, URLs and counts for tabs and gate chips, empty state strings, `TwoZoneMode`, `ActionItems`, `BackgroundItems`, and `Items`.

2. **Component Composition**:
   - `InboxPage(data InboxPageData, assets AssetPaths)` wraps the page in `BaseLayout(LayoutConfig{Title: "Входящие — CTX", ActiveNav: "inbox", Shell: &data.Shell, Assets: assets})`.
   - `BaseLayout` renders `TopNav`, `<main class="ctx-shell min-h-screen" hx-ext="morph" ...>` with `data-stream-epoch`, `data-stream-cursor`, and `data-active-scope` (when `Shell.ActiveRepo` is set), plus `UIFooter`.
   - Cards in action, background, and flat zones use `views/ui/card` (`card.Card`, `card.Header`, `card.Content`, `card.Footer`), gate/stale/author/repo pills use `views/ui/badge`, and action/quick-respond/preview/clear/help buttons use `views/ui/button`, while keeping the exact `<li>` `data-inbox-*` and `data-ucard="compact-muted"` attributes expected by triage JS and tests.

3. **Handler Switch (`internal/api/inbox_page.go`)**:
   - `handleGetInboxHTML` constructs `views.InboxPageData` using `toViewNavShell(buildNavShellForRequest(...))` and renders via `renderTempl(w, req.Context(), http.StatusOK, views.InboxPage(pageData, uiAssets.viewPaths()))`.
   - `handleGetInboxPreviewHTML` remains unchanged.

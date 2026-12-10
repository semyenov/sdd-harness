# Design: UI Thread Page Templ Migration

## Architecture

1. **Typed View Models (`internal/api/views/thread.templ`)**:
   - Define `ThreadPageData` and supporting structs (`ThreadPipelineStep`, `ThreadNextAction`, `ThreadContextItem`, `ThreadHandoff`, `ThreadTaskPage`, `ThreadMessage`, `ThreadTimelineEntry`, `ThreadRecipientOption`, `ThreadActiveAgent`, `ThreadSubscription`) in package `views`.
   - Render `ThreadPage(data ThreadPageData, assets AssetPaths)` using `BaseLayout(LayoutConfig{Title: ..., ActiveNav: "tasks", Shell: &data.Shell, Assets: assets})`.
   - Use `views/ui/card`, `views/ui/badge`, and `views/ui/button` primitives for summary/agent/subscription/handoff cards, status/role/gate badges, and action/submit buttons.
   - Reuse `TOCMobile` and `TOCDesktop` from `internal/api/views/layout.templ` for table of contents rendering.

2. **Contract Preservation**:
   - Keep `#task-live-region` with `data-task-id` and `data-view`, and `#task-view-tabs` with `hx-boost="true"`, `hx-target="#task-live-region"`, `hx-select="#task-live-region"`, `hx-swap="outerHTML"`, `hx-push-url="true"`.
   - Keep `#task-status-header`, `#task-next-action` (`data-next-action-kind`), `#task-handoffs` (`#handoff-{id}` with accept/complete/decline POST forms), `#task-messages` (`#page-{id}` with `data-timeline-kind="checkpoint"` and `data-page-id`, `#msg-{id}` with `data-timeline-kind="message"`, `data-avatar-variant`, and reply/quote action buttons with `data-reply-action`, `data-parent`, `data-quote`, `data-author`, `data-from-address`, `data-author-name`, `data-excerpt`).
   - Keep `#reply-box` with `form[data-thread-composer][data-task-id][data-current-actor]`, `_csrf`, `#reply-parent-id`, `#reply-parent-banner`, `#reply-parent-text`, `#reply-parent-clear`, `#reply-body`, Alpine `shadcnSelect` for `#reply-recipient`, `#reply-kind` switch, and `#reply-delivery-hint`.
   - Keep sidebar cards (Summary, `#task-active-agent`, `#task-subscriptions` with subscribe/unsubscribe POST form) and `TOCDesktop`.
   - Rely on `BaseLayout` for `main` SSE stream attributes (`data-stream-epoch`, `data-stream-cursor`, `data-active-scope`), `TopNav`, and `UIFooter`.

3. **Handler Integration (`internal/api/thread_page_view.go`, `internal/api/thread_page.go`)**:
   - Add `buildTaskThreadTemplData(view threadPageView) views.ThreadPageData` in `internal/api/thread_page_view.go` mapping `threadPageRenderView` to `views.ThreadPageData` and `NavShell` via `toViewNavShell`.
   - Switch `handleGetTaskThreadHTML` and `handlePostTaskThreadReplyHTML` error rendering in `internal/api/thread_page.go` to `renderTempl(w, req.Context(), status, views.ThreadPage(buildTaskThreadTemplData(view), uiAssets.viewPaths()))`.

# Tasks: ui-components-wave2

## Phase 1: Implementation

- [x] **1.1 Add unified Avatar component and unify avatars across views and templates**
  - Add `Avatar` component in `internal/api/views/components.templ` (`human`, `agent`, `system`) and apply unified avatar markup in `nav.templ`, `team.html`, `thread.html`, `action_page.html`.
- [x] **1.2 Replace Push button and Notify checkbox with accessible Switch controls**
  - Update `#tg-notif-push-toggle` in `nav.templ` + `ui_enhance.js` (`role="switch"`, `aria-checked`) and `#reply-kind` in `thread.html` (`role="switch"`, `sr-only peer`).
- [x] **1.3 Add Actions group with quick commands to Cmd+K palette**
  - Update `ui_enhance.js` with `cycleTheme()` and quick actions («Действия») supporting empty query and Russian/English keyword filtering.
- [x] **1.4 Regenerate templ views and Tailwind CSS, add tests, and verify**
  - Run `templ generate`, `tailwindcss --minify`, add tests in `internal/api/`, and verify with `go vet ./...`, `go test -race ./internal/api/...`, and `ctx agent arch check`.

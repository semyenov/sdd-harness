# Tasks: web-ui-editorial-redesign

## Phase 1: Pure-Go Markdown Engine, Syntax Highlighting & TOC

- [x] **1.1 Add server-side pure-Go Markdown highlighting and TOC extractor (`internal/api/markdown_render.go`, `go.mod`)**
  - Promote existing `github.com/alecthomas/chroma/v2` in `go.mod` via `go mod tidy` (no new external dependencies).
  - Implement custom `goldmark` fenced-code renderer with `chroma/v2` CSS-class output (`.chroma`), language header, copy button (`data-copy-code`), and safe `html.EscapeString` fallback.
  - Implement `renderEditorialMarkdown` extracting `h2`/`h3` TOC items with deterministic unique `id="sec-..."` while leaving `h1` untouched and wrapping GFM tables in `.tg-table-wrap`.
  - Keep raw HTML escaping fail-closed (no `html.WithUnsafe()`).

## Phase 2: Editorial/Notion Pure-CSS Design System & Progressive Enhancement Script

- [x] **2.1 Rewrite `internal/api/templates/styles.css` with warm Editorial/Notion design system**
  - Define light and dark surface ladders (`#fbfbfa`/`#ffffff`/`#f4f3ef` and `#191918`/`#21211f`/`#2a2a27`), hairline borders, `[data-theme="light|dark"]` overrides, editorial typography, `tabular-nums`, status dots (`.tg-dot`, `.tg-dot-pulse`), sticky blurred `.tg-topnav` with CSS `a[data-count]::after` counters, `:has(input:checked)` option highlighting, `@view-transition { navigation: auto; }`, `.chroma` syntax colors for light/dark themes, `.tg-split`/`.tg-aside` 2-column responsive layout, and native `<dialog>`/`popover` animations (`@starting-style`).
  - Ensure zero external URLs and zero `<img>`/`data:image/` references (`img-src 'none'` compliance).
- [x] **2.2 Add embedded vanilla JS progressive enhancement (`internal/api/templates/ui_enhance.js`)**
  - Implement theme toggle persistence (`sdd_theme` only, never auth tokens), one-click copy buttons (`[data-copy-code]`, `[data-copy-text]`), keyboard shortcuts (`j`/`k`, `Enter`, `/`, `g i`/`g t`/`g p`/`g s`, `Cmd/Ctrl+Enter`, `?`), native `<dialog id="tg-cmdk">` command palette (`Cmd/Ctrl+K`), and cookie-authenticated `fetch('/api/v1/events', { headers: { 'Recovery-Version': 'recovery.v1', ... } })` live update banner with backoff and `AbortController` cleanup.

## Phase 3: Shared Navigation Shell, ACL Counters, SSE Seed & Template Redesign

- [x] **3.1 Upgrade `internal/api/page_templates.go` and handlers (`inbox_page.go`, `action_pages.go`, `decision_actions.go`, `review_page.go`)**
  - Embed `ui_enhance.js`, add `themeBootScript`, `uiScript`, `cmdkDialog`, and `navShellView` (ACL-filtered inbox/proposal counts, active agent count, `StreamEpoch`/`StreamCursor` from `ReliabilityStore.GetStreamState`, actor display name).
  - Pass `navShellView` and `tocHeadingView` into `/inbox`, `/tasks`, `/proposals`, `/specs`, `/s/{slug}`, `/t/{id}`, `/p/{id}`, and `/r/{id}` without altering unauthenticated `login.html` fail-closed behavior or any REST/ACL/CSRF/Ed25519 logic.
- [x] **3.2 Redesign all 9 HTML templates (`internal/api/templates/*.html`)**
  - Update `inbox.html`, `tasks.html`, `proposals.html`, `specs.html` to wider editorial shell (`.tg-shell`), refined cards with status dots instead of pill soup, and compact collapsible-feeling `"Активные агенты"` strip keeping all ACL links and CSRF release form.
  - Update `spec_detail.html`, `action_page.html`, `thread.html`, `review_page.html` to responsive 2-column `.tg-split` + sticky `.tg-aside` (TOC, metadata, SHA copy button, quick jump to decision/reply/sign).
  - Polish `login.html` with warm editorial centered card preserving `id="login-form"`, `id="token-input"`, `id="login-btn"`, `id="login-error"`.
  - Preserve all test-checked hooks (`.tg-topnav`, `>Входящие</a>`, `<h1 class="tg-title">Входящие</h1>`, `.tg-doc-details`, `aria-label="Поиск по почте"`, `sdd-reviewer-keys`).

## Phase 4: Automated Tests & Verification

- [x] **4.1 Add comprehensive automated tests in `internal/api/editorial_ui_test.go`**
  - Cover every scenario in `specs/action-pages/spec.md`: ACL nav counters, 2-column layout and login isolation, Chroma syntax highlighting + XSS escaping + `h2`/`h3` TOC with `h1` preservation, SSE cursor attributes + `<dialog id="tg-cmdk">` + no-JS form integrity, exact `actionPageCSP` / `Cache-Control: no-store`, and zero external asset URLs.
- [x] **4.2 Run full verification suite**
  - Run `ctx agent check --dir <wt>`, `go test -race ./...`, `go list -f '{{join .Deps "\n"}}' ./cmd/harness-hook`, and `ctx agent spec validate --dir <wt> --change web-ui-editorial-redesign`.

## Phase 5: Dedicated Events Feed Page (`/events`)

- [x] **5.1 Implement pure-Go SSR `/events` page (`internal/api/events_page.go`, `internal/api/templates/events.html`, `internal/api/page_templates.go`, `internal/api/inbox_page.go`, `internal/api/templates/ui_enhance.js`)**
  - Register `GET /events` with auth-before-DB-read, `ListEventsSince`, per-event `canActorSeeEvent` ACL filtering, category tabs (`all`, `mail`, `tasks`, `specs`, `system`), literal `q` filter, newest-first ordering, and deep links.
  - Add `"События"` link to `.tg-topnav`, `g e` shortcut and `/events` entry in `Cmd+K`.
- [x] **5.2 Add automated tests for `/events` and re-run full verification (`internal/api/editorial_ui_test.go`)**
  - Test unauthenticated login gate, ACL filtering of restricted events, category/search filters, CSP/`no-store`, and re-run `ctx agent check` + `go test -race ./...`.

# Capability: adopt-templ-ssr-layout

## ADDED Requirements

### Requirement: Pure-Go templ Component Package and C3 Registration
The system SHALL provide a pure-Go `internal/api/views` package built with `github.com/a-h/templ`, registered inside the `api` component in `openspec/architecture.yaml`, with committed generated `*_templ.go` files and zero Node.js/JS build dependencies.

#### Scenario: C3 architecture and build invariants hold
- **GIVEN** `internal/api/views` is added to `components[id=api].packages` in `openspec/architecture.yaml` and `*_templ.go` files are generated
- **WHEN** `ctx agent arch check` and `go build ./cmd/ctx-serve` are executed
- **THEN** the architecture fitness check passes without import boundary violations
- **AND** `internal/api/views` does not import `internal/api`
- **AND** `cmd/ctx-serve` compiles cleanly with standard `go build` without invoking external JS/Node.js tooling

### Requirement: Shared Shell Components via templ (`TopNav`, `UIFooter`, `TOCMobile`, `TOCDesktop`, `BaseLayout`)
The system SHALL implement `BaseLayout`, `TopNav`, `UIFooter`, `TOCMobile`, and `TOCDesktop` in `internal/api/views/layout.templ` and delegate `hubTopNavHTML`, `hubUIFooterHTML`, `renderTOCMobileHTML`, and `renderTOCDesktopHTML` in `internal/api/page_templates.go` to these generated `templ.Component` functions instead of manual `strings.Builder` HTML concatenation.

#### Scenario: TopNav renders brand, primary links, more popover, badges, and profile controls with parity
- **GIVEN** an authenticated `NavShell` with `ActorName`, `ActorID`, `CSRFToken`, `InboxCount > 0`, `ProposalsCount > 0`, `AgentsCount > 0`, and `AgentsState`
- **WHEN** `hubTopNavHTML` renders via `views.TopNav` for an active section (including a secondary section such as `architecture` or `proposals`)
- **THEN** the output contains `<header class="tg-topbar-wrap">`, the `CTX` brand link to `/inbox`, primary links (`/inbox`, `/tasks`, `/specs`, `/agents`) inside `<span class="tg-topnav-links" hx-boost="true">`, `#tg-nav-more-btn` with `popovertarget="tg-more-popover"` and `data-count`, secondary links (`/proposals`, `/architecture`, `/events`, `/team`) inside `#tg-more-popover`, `#tg-prefs-popover` with theme buttons and `data-logout` + `data-csrf-token`, and `#tg-htmx-bar`
- **AND** the output contains zero inline `style="..."` attributes

#### Scenario: TopNav and TOC automatically escape untrusted text against XSS
- **GIVEN** a `NavShell` whose `ActorName`, `ActorID`, `AgentsState`, or `CSRFToken` contains HTML metacharacters (`<script>alert(1)</script>`, `"`, `'`) and TOC items whose `Text` or `ID` contains HTML metacharacters
- **WHEN** `views.TopNav`, `views.TOCMobile`, and `views.TOCDesktop` are rendered
- **THEN** all HTML special characters in text and attribute values are escaped and no raw `<script>` tags or unescaped attribute breakouts appear in the rendered HTML

#### Scenario: UIFooter renders command palette, SSE toast, and hardened HTMX configuration
- **GIVEN** versioned asset paths from `uiAssets`
- **WHEN** `hubUIFooterHTML` renders via `views.UIFooter`
- **THEN** the output contains `<dialog id="tg-cmdk"`, `#tg-cmdk-input`, `#tg-cmdk-list`, navigation shortcut hints including `g i/t/a/p/s/e/m`, `#tg-sse-toast`, versioned `<script src=...>` tags for `htmx` and `ui_enhance`, and `htmx.config.allowEval=false;htmx.config.selfRequestsOnly=true;htmx.config.includeIndicatorStyles=false;`

#### Scenario: TOCMobile and TOCDesktop handle empty and populated heading lists
- **GIVEN** an empty slice of `web.TOCHeading` and a populated slice of `web.TOCHeading` with heading levels 2 and 3
- **WHEN** `renderTOCMobileHTML` and `renderTOCDesktopHTML` render via `views.TOCMobile` and `views.TOCDesktop`
- **THEN** empty input produces an empty string
- **AND** populated input produces `<details class="tg-toc-mobile">` with item count and `<nav class="tg-aside-card tg-toc-desktop" aria-label="Оглавление">` with `<li class="tg-toc-l2">` / `<li class="tg-toc-l3">` anchor links

### Requirement: Pilot Page Migration (`LoginPage` and `AgentsPage`) and Dead Code Cleanup
The system SHALL migrate `login.html` to `views.LoginPage` and `agents.html` to `views.AgentsPage`, both composed with `@BaseLayout(...)`, remove `templates/login.html`, `templates/agents.html`, `loginPageTmpl`, `agentsPageTmpl`, and remove unused `htmxJS` and `baseCSS` from `internal/api/page_templates.go`.

#### Scenario: Unauthenticated requests render LoginPage via BaseLayout with strict isolation and CSP
- **GIVEN** an unauthenticated HTTP `GET` request to any protected SSR route (such as `/inbox`, `/tasks`, `/agents`, or `/architecture`)
- **WHEN** the handler responds via `renderLoginPage` (`views.LoginPage`)
- **THEN** the response has status `200`, `Content-Security-Policy` equal to `actionPageCSP`, `Cache-Control: no-store`, `<title>Вход — CTX</title>`, `sdd_theme` boot script, versioned stylesheet `<link rel="stylesheet" href="...">`, `#login-form`, `<label class="tg-field-label" for="token-input">`, and the `ctx setup` hint
- **AND** the response does NOT contain `data-stream-epoch`, `data-count=`, `data-agents-state=`, `data-logout`, `localStorage.setItem`, `sessionStorage`, or inline `style="`

#### Scenario: Authenticated GET /agents renders AgentsPage via BaseLayout with HTMX and CSP parity
- **GIVEN** an authenticated user and active agent leases (including waiting, working, stale heartbeat, and file conflict states)
- **WHEN** `GET /agents` (and filtered variants such as `/agents?filter=waiting`) is requested
- **THEN** the response has status `200`, strict CSP (`actionPageCSP`), `Cache-Control: no-store`, `<title>Агенты — CTX</title>`, `TopNav` with active `agents` link, `<main class="tg-shell" data-stream-epoch=... data-stream-cursor=...>`, `#agents-filter-tabs` with HTMX partial-swap attributes, `#agents-list-wrap`, agent cards with `<progress class="tg-agent-progress-bar">`, conflict banners, CSRF `/leases/release` form with `return_to`, and `UIFooter`
- **AND** the response contains zero inline `style="` attributes

#### Scenario: Remaining html/template pages remain functional and dead template helpers are removed
- **GIVEN** the 11 remaining pages in `internal/api/templates/*.html` continue to use `baseTemplateFuncs` (`topNavShell`, `uiFooter`, `tocMobile`, `tocDesktop`, `baseCSSLink`, `themeBootScript`)
- **WHEN** authenticated requests hit `/inbox`, `/tasks`, `/specs`, `/proposals`, `/architecture`, `/events`, `/team` and `go test -race ./internal/api/...` runs
- **THEN** all remaining pages render with `200 OK` and pass all existing UI tests (`editorial_ui_test.go`, `simplify_web_ui_test.go`, `rebrand_ctx_test.go`)
- **AND** `internal/api/page_templates.go` no longer defines unused `htmxJS` or `"baseCSS"` and no longer builds shell/TOC HTML via `strings.Builder`

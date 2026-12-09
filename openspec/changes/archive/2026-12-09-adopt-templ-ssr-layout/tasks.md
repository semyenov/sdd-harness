# Tasks: adopt-templ-ssr-layout

## Phase 1: Dependencies and Architecture Registration

- [x] **1.1 Add `github.com/a-h/templ` and register `internal/api/views` in C3 architecture**
  - Add `github.com/a-h/templ` to `go.mod` / `go.sum` (`go get github.com/a-h/templ`).
  - Add `internal/api/views` to `components[id=api].packages` in `openspec/architecture.yaml`.
  - Verify: `ctx agent arch check --dir .`

## Phase 2: Shared Shell Components in `internal/api/views`

- [x] **2.1 Create `internal/api/views/types.go` and `internal/api/views/layout.templ`**
  - Define `AssetPaths`, `NavShell`, `LayoutConfig`, `AgentCard`, `AgentsPageData` and `//go:generate go run github.com/a-h/templ/cmd/templ@latest generate`.
  - Implement `BaseLayout`, `TopNav`, `UIFooter`, `TOCMobile`, `TOCDesktop` in `internal/api/views/layout.templ` with 100% DOM, CSS class, `hx-boost`, `popovertarget`, `data-stream-epoch`, `data-stream-cursor`, `CTX` brand, and strict CSP parity (zero inline `style=`).
  - Run `go run github.com/a-h/templ/cmd/templ@latest generate -path internal/api/views` to produce `layout_templ.go`.
  - Verify: `go build ./internal/api/views/...`

- [x] **2.2 Replace manual `strings.Builder` HTML assembly in `internal/api/page_templates.go`**
  - Add `(uiAssetRegistry).viewPaths() views.AssetPaths` in `internal/api/ui_assets.go`.
  - Delegate `hubTopNavHTML`, `hubUIFooterHTML`, `renderTOCMobileHTML`, `renderTOCDesktopHTML` in `internal/api/page_templates.go` to `views.TopNav`, `views.UIFooter`, `views.TOCMobile`, `views.TOCDesktop`.
  - Remove dead `htmxJS` variable and dead `"baseCSS"` entry from `baseTemplateFuncs` in `internal/api/page_templates.go` (keep `telegraphBaseCSS` and `uiEnhanceJS` used by tests).
  - Add `renderTempl` and `renderLoginPage` helpers in `internal/api/page_templates.go`.
  - Verify: `go test -race -run 'TestSimplifyWebUI|TestRebrandCTX|TestEditorial' ./internal/api`

## Phase 3: Pilot Pages (`LoginPage` and `AgentsPage`)

- [x] **3.1 Migrate `login.html` to `internal/api/views/login.templ`**
  - Implement `LoginPage(assets AssetPaths)` using `@BaseLayout(...)` with `Shell: nil` (no `TopNav`, `UIFooter`, `data-stream-epoch`, `data-logout`, or inline `style=`).
  - Generate `internal/api/views/login_templ.go`.
  - Replace all `loginPageTmpl.Execute(buf, nil)` calls across `internal/api/*.go` with `renderLoginPage(w, req.Context())`.
  - Remove `loginPageTmpl` from `internal/api/page_templates.go` and delete `internal/api/templates/login.html`.
  - Verify: `go test -race -run 'TestRebrandCTX|TestSimplifyWebUI|TestEditorial' ./internal/api`

- [x] **3.2 Migrate `agents.html` to `internal/api/views/agents.templ`**
  - Implement `AgentsPage(data AgentsPageData, assets AssetPaths)` using `@BaseLayout(...)` with `ActiveNav: "agents"` and `Shell: &data.Shell`, preserving all HTMX filter attributes, empty state, cards, `<progress>`, conflict banners, stale heartbeat indicators, and CSRF `/leases/release` form.
  - Generate `internal/api/views/agents_templ.go`.
  - Update `handleGetAgentsHTML` in `internal/api/agents_page.go` to render `views.AgentsPage`, remove `agentsPageTmpl`, and delete `internal/api/templates/agents.html`.
  - Verify: `go test -race -run 'TestAgents|TestRebrandCTX|TestEditorial' ./internal/api`

## Phase 4: Verification

- [x] **4.1 Add dedicated unit and HTTP tests in `internal/api/templ_ssr_test.go`**
  - Cover every `Scenario:` in `openspec/changes/adopt-templ-ssr-layout/specs/adopt-templ-ssr-layout/spec.md`: `TopNav` badges/popovers/XSS escaping, `UIFooter` cmdk/toast/htmx config, `TOCMobile`/`TOCDesktop` empty and populated states + XSS escaping, `BaseLayout` unauthenticated vs authenticated modes, `LoginPage` isolation/CSP, `AgentsPage` full SSR & HTMX parity, and absence of manual `strings.Builder` HTML tags in `page_templates.go`.
  - Verify: `go test -race -run TestTemplSSR ./internal/api`

- [x] **4.2 Run full verification suite**
  - Run `go vet ./...`, `go test -race ./...`, `ctx agent spec validate --dir .`, and `ctx agent arch check --dir .`.

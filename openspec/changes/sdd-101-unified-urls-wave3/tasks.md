# Tasks: SDD-101 Единые канонические URL CTX Hub -- Волна 3

Все автоматизированные тесты MUST быть герметичными (`t.TempDir()`, изоляция `CTX_HOME`/`HOME`, in-memory `store.NewMemoryStore()` или одноразовый контейнер PostgreSQL 17) и MUST NOT читать или изменять хостовый `~/.ctx` или рабочие `.worktrees/`.

## Вертикальные срезы реализации

### Срез 1: Fail-closed хелпер `JoinBaseURL`, резолверы с legacy fallback и унификация `canonical_urls.go` (`internal/contracts`, `internal/api`)
- [x] Добавить stdlib-only функции `ValidateCanonicalRelativePath` и `JoinBaseURL` в `internal/contracts/weburl.go` и покрыть позитивными и негативными тестами (`javascript:`, userinfo, `//evil`, `..`, пустой `baseURL`) в `internal/contracts/weburl_test.go`.
- [x] Добавить в `internal/contracts/adr.go`, `internal/store/interface.go` (`SpecRecord`, `ProposalRecord`, `SearchHit`) и `internal/contextpack/pack.go` (`MaterialItem`) добавочные поля `WebURL string` (`json:"web_url,omitempty"`).
- [x] Добавить в `internal/api/url_resolver.go` единые резолверы с безопасным legacy fallback (`resolveTaskCanonicalURLWithFallback`, `resolveActionPageCanonicalURLWithFallback`, `resolveReviewCanonicalURLWithFallback`, `resolveProposalCanonicalURLWithFallback`, `resolveSpecCanonicalURLWithFallback`, `resolveADRCanonicalURLWithFallback`) и перевести `internal/api/canonical_urls.go` на делегирование в `internal/contracts`.
- [x] Проверить: `go test -race ./internal/contracts ./internal/api -run 'TestJoinBaseURL|TestValidateCanonicalRelativePath|TestCanonicalFallback'`.

### Срез 2: Сайдбар, хлебные крошки, `POST /ui/repo` и атрибуты `<main>` (`internal/api`, `internal/api/views`)
- [x] Расширить `navShellView` (`internal/api/page_templates.go`) и `views.NavShell` / `views.LayoutConfig` (`internal/api/views/types.go`) полями `ActiveProject`, `ActiveRepoSlug`, `ScopePrefix`, `ProjectPrefix` и `PageKind`; обновить `mainStreamAttrs` для вывода `data-page-kind`, `data-scope-prefix` и `data-project-prefix` на `<main>`.
- [x] Обновить `internal/api/views/nav.templ` (`TopNav`, `ContentHeader`, `navSectionHrefForShell`): ссылки разделов в сайдбаре и хлебных крошках строятся с учетом `ScopePrefix` / `ProjectPrefix`, глобальные `/inbox`, `/projects`, `/team` остаются в корне; добавить пункт `/projects` в навигацию.
- [x] Обновить `handlePostUIRepo` и `sanitizeRepoReturnTo` в `internal/api/repo_scope.go` для редиректа `303 See Other` на канонический URL нового scope (`/`, `/<project>/<section>`, `/<project>/<repo>/<section>`) с сохранением CSRF, `Cache-Control: no-store` и fail-closed защиты от open-redirect.
- [x] Выполнить `templ generate` для обновления `*_templ.go`.
- [x] Проверить: `go test -race ./internal/api -run 'TestSDD101Wave3_Sidebar|TestSDD101Wave3_RepoSwitcher|TestGlobalRepoSwitcher'`.

### Срез 3: Сквозные канонические ссылки SSR-страниц и `data-copy-url` на всех 6 детальных карточках (`internal/api`, `internal/api/views`)
- [x] Перевести генерацию ссылок на канонические резолверы во всех SSR-обработчиках и шаблонах:
  - `tasks_page.go`, `thread_page_view.go`, `views/thread.templ`, `routes_task_continuity.go`, `task_subscriptions.go`;
  - `action_pages_ssr.go`, `action_pages_respond.go`, `views/action_page.templ`;
  - `review_page.go`, `views/review_page.templ`;
  - `proposals_page.go`, `views/proposals.templ`, `views/proposal_detail.templ`;
  - `ui_adrs.go`, `views/adrs.templ`;
  - `specs_page.go`, `views/spec_detail.templ`;
  - `events_page.go`, `timeline_page.go`, `agents_page.go`, `agent_leases.go`, `inbox_page.go`, `task_mail_inbox.go`, `ui_search.go`, `ui_notifications.go`, `architecture_page.go`, `architecture_svg.go`.
- [x] Унифицировать `data-copy-url` на всех 6 детальных карточках (`spec_detail.templ`, `proposal_detail.templ`, `thread.templ`, `action_page.templ`, добавить в `adrs.templ` и `review_page.templ`).
- [x] Записывать канонический относительный `web_url` в `payload` событий при `AppendEvent` (`action_pages.go`, `action_pages_respond.go`, `task_mail_messages.go`, `handoffs.go`, `tasks.go`, `routes_proposals.go`, `routes_specs.go`).
- [x] Выполнить `templ generate`.
- [x] Проверить: `go test -race ./internal/api -run 'TestSDD101Wave3_SSR|TestSDD101Wave3_CopyURL|TestSDD101Wave3_Search|TestSDD101Wave3_Events'`.

### Срез 4: Устойчивый клиентский JavaScript (`internal/api/templates/ui/`)
- [x] Обновить `internal/api/templates/ui/30_sse_refresh.js`: перевести `getSoftRefreshTarget()` на чтение `data-page-kind` с `<main>` (без проверки `window.location.pathname === "/tasks"` / `startsWith("/tasks/")`) и обновить `describeSSEEvent()` для приоритетного чтения `web_url`/`url_path`/`page_path`/`thread_path` с проверкой `isSafeCmdkHref` и безопасным fallback.
- [x] Обновить `internal/api/templates/ui/10_cmdk.js` и `internal/api/templates/ui/20_inbox_triage.js`: добавить fail-closed helper `resolveScopedNavHref(section)` по `data-scope-prefix` / `data-project-prefix` с `<main>`, перевести на него хоткеи `g t`, `g s`, `g p`, `g d`, `g a`, `g r`, `g e`, `g l` (оставляя `g i` -> `/inbox`, `g m` -> `/team`, `/projects` в корне) и навигацию Cmd+K, обновить селектор сбора ссылок страниц действий (`a[href*='/pages/']`) и передачу `data-active-scope` в `fetchCmdkSearch`.
- [x] Проверить: `go test -race ./internal/api -run 'TestSDD101Wave3_FrontendJS|TestStrictSSE|TestHxBoost'`.

### Срез 5: REST API, MCP и исходящие уведомления (`internal/api`, `internal/mcp`, `internal/notify`, `cmd/ctx-serve`)
- [x] Перевести ответы REST API (`action_pages.go`, `decision_routes.go`, `task_mail_messages.go`, `task_mail_helpers.go`, `task_mail_inbox.go`, `handoffs.go`, `ui_notifications.go`, `ui_search.go`, `routes_specs.go`, `routes_proposals.go`, `routes_adrs.go`) на канонические пути с сохранением всех имен полей OpenAPI и добавочных `web_url` (`omitempty`).
- [x] Добавить `CTX_PUBLIC_URL` в `cmd/ctx-serve/main.go` (с fail-closed валидацией на старте) и `PublicBaseURL` в `api.Dependencies`.
- [x] Добавить `Options{PublicBaseURL}` и `NewHandlerWithOptions` в `internal/mcp/server.go`; заполнить `web_url` в `sdd_get_spec`, `sdd_get_adr`, `sdd_list_adrs`, `sdd_get_context_pack` и `sdd_search_context` через `internal/contracts` + `JoinBaseURL`.
- [x] Обновить генерацию `NotificationEvent.WebURL` в `internal/api/action_pages.go` (через канонический резолвер + `PublicBaseURL`) и добавить fail-closed валидацию `WebURL` в `internal/notify/dispatcher.go`.
- [x] Проверить: `go test -race ./internal/api ./internal/mcp ./internal/notify ./cmd/ctx-serve -run 'TestSDD101Wave3|TestMCP|TestDispatch'`.

### Срез 6: CLI, ctxclient и TUI (`cmd/ctx`, `internal/ctxclient`, `internal/tui/inlinehelper`)
- [x] Перевести `buildPageURL` в `cmd/ctx/agent_page.go` на `contracts.JoinBaseURL`; обновить `cmd/ctx/agent_page.go`, `agent_mail.go`, `agent_handoff.go`, `agent_journal.go`, `spec_proposal_cmd.go`, `agent_proposal_wait.go`, `team_decision.go`, `core_cmd.go` для вывода единых канонических браузерных адресов.
- [x] Добавить поле `spec_url` в JSON-вывод и строку `Ссылка:` в текстовый вывод `ctx agent spec get` / `ctx spec get`.
- [x] Обновить `ctx open [section]` (`cmd/ctx/auth_doctor.go`) с поддержкой локального scope (`--project`, `--repo`, `--all-repos`, автоопределение через `ResolveRepoID`) и расширенных разделов (`projects`, `adrs`, `architecture`, `agents`, `timeline`, `team`), сохраняя глобальный корень для `inbox`, `projects`, `team`.
- [x] Обновить `internal/tui/inlinehelper/helper.go` (`canonicalReviewURL` и `canonicalURL`) для использования канонических адресов из `internal/contracts` / ответов API.
- [x] Проверить: `go test -race ./cmd/ctx ./internal/ctxclient ./internal/tui/inlinehelper`.

### Срез 7: Сквозные приемочные тесты, архитектурные и полные проверки
- [x] Добавить приемочные тесты Волны 3, проверяющие совпадение канонических URL между кнопкой `data-copy-url` в Web UI, REST API, `ctx agent` CLI, TUI, MCP `web_url` и `NotificationEvent.WebURL`, а также все негативные сценарии (open-redirect, невалидные схемы, legacy fallback без `project_id`/`repo_slug`).
- [x] Прогнать полный `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate --dir .`).
- [x] Прогнать `ctx agent arch check --dir .` и подтвердить `0` нарушений C3-границ без правок `openspec/architecture.yaml`.

## Таблица соответствия сценариев и тестов (Scenario -> Test Mapping)

| Capability | Scenario | Automated Test(s) | Package |
|------------|----------|-------------------|---------|
| `web-ui-and-design-system` | Сайдбар и хлебные крошки генерируют проектные, репозиторные и глобальные ссылки по активному scope | `TestSDD101Wave3_SidebarAndBreadcrumbCanonicalLinks` | `internal/api` |
| `web-ui-and-design-system` | Переключение проекта и репозитория в POST /ui/repo перенаправляет на канонический URL | `TestSDD101Wave3_RepoSwitcherCanonicalRedirect` | `internal/api` |
| `web-ui-and-design-system` | Невалидный или внешний return_to в POST /ui/repo отклоняется без open-redirect | `TestSDD101Wave3_RepoSwitcherRejectsOpenRedirect` | `internal/api` |
| `web-ui-and-design-system` | Карточки списков, поиск Cmd+K, лента событий, тред и страницы действий используют единые канонические ссылки | `TestSDD101Wave3_SSRListsSearchEventsAndDetailsCanonicalLinks` | `internal/api` |
| `web-ui-and-design-system` | Единая кнопка data-copy-url присутствует с каноническим адресом на всех шести детальных карточках | `TestSDD101Wave3_CopyURLButtonAcrossAllSixDetailCards` | `internal/api` |
| `web-ui-and-design-system` | Legacy-сущности без project_id или repo_slug используют безопасный fallback без битых путей | `TestSDD101Wave3_LegacyEntitiesSafeFallbackWithoutDoubleSlash` | `internal/api`, `internal/contracts` |
| `web-ui-and-design-system` | SSE soft-refresh работает по data-page-kind на проектных, репозиторных и детальных маршрутах | `TestSDD101Wave3_FrontendJS_SSESoftRefreshByPageKind` | `internal/api` |
| `web-ui-and-design-system` | describeSSEEvent использует канонический путь из payload и отклоняет опасные URL | `TestSDD101Wave3_FrontendJS_SSEDescribeSafeCanonicalURL` | `internal/api` |
| `web-ui-and-design-system` | Хоткеи g+буква и навигация Cmd+K учитывают data-scope-prefix и сохраняют глобальные разделы в корне | `TestSDD101Wave3_FrontendJS_ScopedHotkeysAndCmdk` | `internal/api` |
| `web-ui-and-design-system` | Поврежденный или вредоносный data-scope-prefix отклоняется клиентским JS в режиме fail-closed | `TestSDD101Wave3_FrontendJS_RejectsMalformedScopePrefix` | `internal/api` |
| `web-ui-and-design-system` | REST API возвращает канонические иерархические пути с сохранением совместимости полей OpenAPI | `TestSDD101Wave3_RESTAPICanonicalPathsAndBackcompat` | `internal/api` |
| `web-ui-and-design-system` | Исходящие уведомления передают канонический WebURL и fail-closed блокируют опасные схемы и секреты | `TestSDD101Wave3_NotifyCanonicalWebURLAndFailClosedValidation` | `internal/api`, `internal/notify` |
| `ctx-cli-and-home` | Команды ctx agent page, mail, handoff, propose и spec get выводят канонический URL, совпадающий с Web UI | `TestSDD101Wave3_CLICanonicalURLsMatchWebUI` | `cmd/ctx` |
| `ctx-cli-and-home` | Команда ctx open учитывает активный локальный проект или репозиторий и сохраняет глобальные разделы | `TestSDD101Wave3_CtxOpenScopedAndGlobalSections` | `cmd/ctx` |
| `ctx-cli-and-home` | TUI inlinehelper формирует канонические ссылки ресурсов с безопасным fallback для legacy-записей | `TestSDD101Wave3_TUICanonicalURLsAndLegacyFallback` | `internal/tui/inlinehelper` |
| `ctx-cli-and-home` | Инструменты MCP возвращают каноническое поле web_url с учетом CTX_PUBLIC_URL | `TestSDD101Wave3_MCPToolsReturnCanonicalWebURL` | `internal/mcp` |
| `ctx-cli-and-home` | JoinBaseURL, ctx open и MCP отклоняют невалидный базовый URL, userinfo и попытки open-redirect | `TestSDD101Wave3_CLIMCPFailClosedURLValidation` | `internal/contracts`, `cmd/ctx`, `internal/mcp` |

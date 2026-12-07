# Tasks: inbox-triage-and-response

## Phase 1: Store Pagination Support for `/events`

- [x] **1.1 Add `ListEventsBefore` to store layer and sqlc**
  - Files: `internal/store/queries/events.sql`, `internal/store/dbgen/events.sql.go`, `internal/store/interface.go`, `internal/store/memory.go`, `internal/store/postgres.go`.
  - Add `ListEventsBefore(ctx, beforeSeq int64, limit int) ([]contracts.Event, error)` returning events with `seq < beforeSeq` (or latest when `beforeSeq <= 0`) ordered `seq DESC`.
  - Verify: `go test ./internal/store/...` (unit test for `MemoryStore.ListEventsBefore` and PG compile/integration test).

## Phase 2: `/inbox` OOB Sync, Compact Active Agents, and `return_to` Flow

- [x] **2.1 Implement `/inbox` `hx-select-oob` filter sync and `return_to` links**
  - Files: `internal/api/inbox_page.go`, `internal/api/page_templates.go`, `internal/api/templates/inbox.html`.
  - Add `ActiveSelectionLabel`, stable IDs (`#inbox-selection-kicker`, `#inbox-scope-tabs`, `#inbox-gate-chips`, `#inbox-clear-search`, `#inbox-task-filter`), `hx-select-oob` on search form/input and filter links, and append `return_to` to `/p/{id}` links from `/inbox`.
  - Keep `<input type="search" name="q">` outside swap targets and preserve standard GET form behavior without JS.
  - Verify: `go test ./internal/api -run "TestEditorial|TestTaskMail|TestTieredGates|TestInboxTriage"`.

- [x] **2.2 Compress Active Agents strip and clean route suffixes on `/inbox`, `/tasks`, and cards**
  - Files: `internal/api/agent_leases.go`, `internal/api/inbox_page.go`, `internal/api/page_templates.go`, `internal/api/templates/inbox.html`, `internal/api/templates/tasks.html`, `internal/api/templates/proposals.html`, `internal/api/templates/action_page.html`, `internal/api/templates/thread.html`, `internal/api/events_page.go`, `internal/api/templates/styles.css`.
  - Add `summarizeActiveAgents` with 1-line summary (active count, waiting count + ACL-checked `/p/{id}` links, conflict badges) and move detailed worktree/phase/heartbeat rows and CSRF `"Освободить"` form inside native `<details>`.
  - Remove redundant `(/p)`, `(/t)`, `(/r)` suffixes from card/link labels while preserving all real `href` values and existing test hooks.
  - Verify: `go test ./internal/api -run "TestAgentLeases|TestEditorial|TestUnified"`.

## Phase 3: `/p/{id}` Draft Preservation, Stale SHA State, and `/s/{slug}` Button

- [x] **3.1 Preserve form input on recoverable `/p/{id}` errors, clarify 409 SHA state, and render receipt return link**
  - Files: `internal/api/action_pages.go`, `internal/api/page_templates.go`, `internal/api/templates/action_page.html`, `internal/api/templates/styles.css`.
  - Harden `safeInboxReturnPath` with `url.Parse` (`Path == "/inbox"`, empty scheme/host).
  - Support `return_to` query param on `GET /p/{id}` and hidden `inbox_return_to` on `POST /p/{id}/respond` (preserving `return_to` immediate redirect for L1 quick-respond) and render `"Вернуться к выборке"` on the receipt without adding `<form>`.
  - Pass `actionPageDraft` (`SelectedIDs`, `ConfirmL3`, `Comment`, annotation fields, `ErrorField`) through `writeRespondError` (clearing secret/PII fields rejected by fail-closed scanner), render field-level error with `aria-invalid`, `aria-describedby`, and `autofocus`.
  - On `409 Conflict` (stale SHA / already answered or closed), reload current page state and display explicit stale-snapshot status banner.
  - Verify: `go test ./internal/api -run "TestActionPages|TestActionPageClose|TestTieredGates|TestInboxTriage"`.

- [x] **3.2 Rename `/s/{slug}` approval button to "Открыть согласование"**
  - Files: `internal/api/templates/spec_detail.html`.
  - Update passport CTA button text from `"Утвердить спецификацию (/p)"` to `"Открыть согласование"`.
  - Verify: `go test ./internal/api -run "TestUnifiedDecisions|TestEditorial|TestInboxTriage"`.

## Phase 4: `/t/{id}` Reply/Quote Separation and Thread Navigation

- [x] **4.1 Separate "Ответить" and "Цитировать", fix "Отменить", and add "К переписке (N)" anchor**
  - Files: `internal/api/inbox_page.go`, `internal/api/page_templates.go`, `internal/api/templates/thread.html`, `internal/api/templates/styles.css`.
  - Add `ReplyExcerpt` to `threadMessageView`; add `"К переписке (N)"` anchor to `#task-messages` near the thread heading.
  - Make `"Ответить"` primary action (sets `parent_id`, shows author + excerpt banner, auto-switches recipient while remembering previous value without inserting quote) and `"Цитировать"` secondary action (binds + inserts Markdown quote).
  - On `"Отменить"`, clear `parent_id`, hide banner, restore auto-switched recipient if not manually changed, and preserve user-typed text in `#reply-body`.
  - Keep recipient selector structure untouched to avoid conflicts with Wave 1 `"По capability"` addressing.
  - Verify: `go test ./internal/api -run "TestTaskThreadContext|TestTaskMail|TestInboxTriage"`.

## Phase 5: `/s/{slug}` Mobile Reading Order and H4 `Scenario:` Anchors

- [x] **5.1 Add deterministic `id` anchors to `<h4>` without polluting `.tg-toc` or `<h1>`**
  - Files: `internal/api/markdown_render.go`.
  - Assign deterministic unique `id="sec-..."` to `h2`, `h3`, and `h4` headings; append only `h2` and `h3` to `toc`; never assign `id` to `h1`.
  - Verify: `go test ./internal/api -run "TestEditorialMarkdown|TestInboxTriage"`.

- [x] **5.2 Reorder `/s/{slug}` mobile layout with collapsed native `<details>` TOC**
  - Files: `internal/api/templates/spec_detail.html`, `internal/api/templates/styles.css`.
  - Add `.tg-spec-split`, `.tg-spec-head`, collapsed `<details class="tg-spec-mobile-toc">` (shown only at `<= 1039px`), and `.tg-spec-body-wrap` so narrow viewports read: title + revision -> collapsed TOC -> passport -> body, while desktop (`>= 1040px`) preserves the 2-column `.tg-split` layout.
  - Verify: `go test ./internal/api -run "TestEditorialUI|TestInboxTriage"`.

## Phase 6: `/events` Window Transparency and GET Pagination

- [x] **6.1 Implement `/events` window labeling, empty states, and GET `before_id` pagination**
  - Files: `internal/api/events_page.go`, `internal/api/templates/events.html`, `internal/api/templates/styles.css`.
  - Use `ListEventsBefore(ctx, beforeID, 401)` with `canActorSeeEvent` filtering on every event, compute `ScannedCount`, `ShownCount`, `HasOlder`, `OlderURL` (`before_id`), and `LatestURL` preserving `category` and `q`.
  - Display explicit scan-window caption, accurate empty state, and standard GET `"Ранее"` link; sync category tabs and clear-search control via `hx-select-oob`.
  - Verify: `go test ./internal/api -run "TestEditorialEvents|TestInboxTriage"`.

## Phase 7: Automated Tests and Full Verification

- [x] **7.1 Add comprehensive automated tests covering every OpenSpec scenario**
  - Files: `internal/api/inbox_triage_test.go`, `internal/store/task_mail_test.go` (or dedicated `events_before_test.go`).
  - Cover all scenarios from `specs/action-pages/spec.md`, including ACL isolation, open-redirect rejection, fail-closed secret non-reflection, H4 anchors vs TOC/H1, and no-JS fallback.
  - Verify: `go test -race ./...`, `go vet ./...`, and `ctx agent spec validate --dir . --change inbox-triage-and-response`.

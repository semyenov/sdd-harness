# Global Repository Switcher in Web UI Sidebar

## ADDED Requirements

### Requirement: Sidebar Repository Switcher and Cookie Persistence
Web UI MUST render a global repository switcher in the left navigation sidebar and persist the selected repository in the `ctx_repo` cookie via `POST /ui/repo`.

#### Scenario: Switching to a specific repository sets ctx_repo cookie
- **WHEN** an authenticated user submits `POST /ui/repo` with `repo=service-a` and `return_to=/tasks`
- **THEN** the server responds with `303 See Other` redirecting to `/tasks`
- **AND** sets the `ctx_repo` cookie to `service-a` with `Path=/`, `HttpOnly=false`, and `SameSite=Lax`.

#### Scenario: Switching to All Repositories clears ctx_repo cookie
- **WHEN** an authenticated user submits `POST /ui/repo` with empty `repo` (or `repo=all`) and `return_to=/tasks?repo=service-a`
- **THEN** the server responds with `303 See Other` redirecting to `/tasks` without the stale `repo` query parameter
- **AND** clears the `ctx_repo` cookie (`Max-Age=0` / expired).

#### Scenario: Open redirect protection on return_to
- **WHEN** an authenticated user submits `POST /ui/repo` with an external `return_to=https://evil.example/phish`
- **THEN** the server ignores the external URL and redirects to `/inbox`.

### Requirement: Repository Resolution Priority
All repository-scoped Web UI pages MUST resolve the active repository with explicit URL query parameter `?repo=` taking precedence over the `ctx_repo` cookie.

#### Scenario: Explicit URL query parameter overrides ctx_repo cookie
- **WHEN** a user has cookie `ctx_repo=service-a` and requests `GET /specs?repo=service-b`
- **THEN** the page filters data for `service-b` rather than `service-a`.

#### Scenario: Cookie ctx_repo applies when URL has no repo parameter
- **WHEN** a user has cookie `ctx_repo=service-a` and requests `GET /tasks` without `?repo=`
- **THEN** the page filters data for `service-a`
- **AND** the sidebar switcher shows `service-a` as selected.

### Requirement: Cross-Cutting Page Isolation and Navigation Counters
When an active repository is resolved, all working pages and sidebar/header counters MUST be scoped to that repository.

#### Scenario: Inbox page and sidebar counter reflect active repository
- **WHEN** a user has cookie `ctx_repo=service-a` and there are pending inbox items in both `service-a` and `service-b`
- **THEN** `GET /inbox` displays only items belonging to `service-a`
- **AND** the `Входящие` badge count in the sidebar reflects only `service-a` items.

#### Scenario: Working pages filter content by active repository
- **WHEN** a user has cookie `ctx_repo=service-a`
- **THEN** `GET /tasks`, `GET /proposals`, `GET /specs`, `GET /agents`, `GET /architecture`, `GET /timeline`, and `GET /events` display only entities scoped to `service-a`.

#### Scenario: All Repositories mode displays compact repository badges
- **WHEN** a user has no `ctx_repo` cookie (or `All Repositories` mode is active) and requests a working page containing items from `service-a` and `service-b`
- **THEN** items from both repositories are displayed
- **AND** each repository-bound item displays a compact repository badge identifying its `repo_id`.

### Requirement: Global Team Page Exclusion
The `/team` page MUST remain global across all repositories regardless of the `ctx_repo` cookie.

#### Scenario: Team page is not filtered by ctx_repo
- **WHEN** a user has cookie `ctx_repo=service-a` and requests `GET /team`
- **THEN** `/team` displays all team members globally without repository filtering
- **AND** the left sidebar still renders the repository switcher reflecting `service-a`.

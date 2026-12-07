# Design: Единая Go SSR страница обзора (`unified-ssr-hub`)

## Architecture

### 1. Единая навигация и точка входа `GET /`
- В `internal/api/inbox_page.go` (`registerInboxAndThreadHTMLRoutes`):
  - `GET /` -> `http.Redirect(w, req, "/inbox", http.StatusFound)`.
  - `GET /tasks` -> `handleGetTasksHTML(w, req, deps)`.
  - `GET /specs` -> `handleGetSpecsHTML(w, req, deps)`.
  - `GET /s/{slug}` -> `handleGetSpecHTML(w, req, deps)`.
- Во всех HTML-шаблонах (`inboxPageTmpl`, `tasksPageTmpl`, `specsPageTmpl`, `specDetailPageTmpl`, `threadPageTmpl`, `actionPageTmpl`, `reviewPageTmpl`) добавляется компактная верхняя полоса навигации `.tg-topnav` (4 текстовые ссылки: `Входящие`, `Все и архив`, `Задачи`, `Спецификации` с подсветкой активного раздела) в стиле `telegraphBaseCSS` без сайдбара и без JS.

### 2. Архив отвеченных страниц в `/inbox?scope=all` и `GET /api/v1/inbox?scope=all`
- В `internal/api/task_mail.go` (`buildUnifiedInbox`):
  - При `scope == "all"` запрашиваем `repo.ListActionPages(ctx, store.ActionPageFilter{TaskID: filterTaskID, Status: "", Limit: 200})` (т.е. и `open`, и `answered`), тогда как для `scope == "mine"` и `scope == "waiting"` сохраняется `Status: store.ActionPageStatusOpen`.
  - Для каждой `ActionPage` строго применяется `canAccessCached(p.Audience, p.CreatedBy, p.RecipientActorID, p.TaskID, "")`.
  - Если `p.Status == store.ActionPageStatusAnswered && p.Response != nil`:
    - `UpdatedAt` устанавливается в `p.Response.RespondedAt` (если не zero, иначе `p.CreatedAt`), чтобы свежие ответы/отчеты были наверху хронологии.
    - В `InboxItem` добавляется опциональное поле `ResponseSummary string` (например `Ответил dev-1: A` или короткий label выбранных опций — без сырого комментария в списке), отображаемое бейджем `Отвечен` на `/inbox?scope=all`.

### 3. Обзор задач `GET /tasks`
- `handleGetTasksHTML`:
  1. `authenticateHTTPRequest` ДО любых запросов к `deps.Repo` (при ошибке -> `loginPageTmpl` с `200 OK`).
  2. Читает `tasks := deps.Repo.ListTasks(ctx, store.TaskFilter{Limit: 200})`.
  3. Читает видимые текущему актору `pages` (`Limit: 200`, фильтр `canAccessTaskMail`) и `messages` (`Limit: 500`, фильтр `canAccessTaskMail`) для подсчета по `task_id`:
     - `OpenPageCount` (открытые видимые `/p/{id}`),
     - `TotalPageCount` (все видимые `/p/{id}`),
     - `MessageCount` (видимые сообщения в `/t/{task_id}`).
  4. Для каждой задачи читает `wf := deps.Repo.ReadWorkflow(ctx, t.ID)`:
     - `LatestVersion = latestWorkflowVersion(wf)`,
     - если `wf.Pending != nil`, формирует `ReviewPath = "/review/" + t.ID + "?snapshot=" + sha`.
  5. Рендерит `tasksPageTmpl` со ссылками на `/t/{task_id}`, `/inbox?scope=all&task_id={task_id}` и `/review/{task_id}?snapshot=...`.

### 4. Обзор и чтение спецификаций `GET /specs` и `GET /s/{slug}`
- `handleGetSpecsHTML`:
  1. `authenticateHTTPRequest` ДО чтения из БД (при ошибке -> `loginPageTmpl`).
  2. Читает `specs := deps.Repo.ListSpecs(ctx)`, сортирует по `Slug` (детерминированно).
  3. Рендерит `specsPageTmpl`: список спецификаций с `Slug`, `Title`, `Status`, `Revision`, `shortSHA(CurrentSHA256)`, `UpdatedAt` и ссылкой `/s/{slug}`.
- `handleGetSpecHTML`:
  1. `authenticateHTTPRequest` ДО чтения из БД (при ошибке -> `loginPageTmpl`).
  2. Валидирует `slug := strings.TrimSpace(chi.URLParam(req, "slug"))` (непустой, без `/` и `..`).
  3. Читает `spec, err := deps.Repo.GetSpecBySlug(ctx, slug)` -> `404` при `store.ErrNotFound`.
  4. Если `spec.BodyText == ""` и `spec.SourceMaterialID != ""`, подгружает `mat, err := deps.Repo.GetMaterial(ctx, spec.SourceMaterialID)` (только если `mat.Exposure == contracts.ExposureActive && (mat.Zone == contracts.ZoneConfirmed || mat.Zone == contracts.ZoneTeam)`).
  5. Рендерит `spec.BodyText` через `renderSafeMarkdown` (Goldmark без `WithUnsafe()`) в `specDetailPageTmpl` со строгим CSP `actionPageCSP`.

### 5. Правило полных Markdown-отчетов в навыке `sdd-harness`
- В `.agents/skills/sdd-harness/step-02-spec.md` и `step-05-finalize-and-sync.md` фиксируется явное правило: при публикации ActionPage на чекпоинтах или для отчета о работе передавать полный, самодостаточный структурированный Markdown-отчет (заголовки `##`, списки, файлы, результаты ревью и проверок) через `ctx agent page create --input` / `--input-file`, не сжимая содержание в один абзац.

## Code Map

- `internal/api/task_mail.go` -- расширение `InboxItem` (`ResponseSummary`), включение `answered` ActionPage в `buildUnifiedInbox` при `scope == "all"`.
- `internal/api/inbox_page.go` -- маршруты `GET /`, `GET /tasks`, `GET /specs`, `GET /s/{slug}`, обработчики `handleGetTasksHTML`, `handleGetSpecsHTML`, `handleGetSpecHTML`, отображение статуса/выбора отвеченных страниц в `/inbox`.
- `internal/api/page_templates.go` -- общая верхняя навигация `.tg-topnav` во всех Go SSR шаблонах + шаблоны `tasksPageTmpl`, `specsPageTmpl`, `specDetailPageTmpl`.
- `internal/api/unified_hub_test.go` -- автоматизированные тесты для всех новых сценариев (редирект `/`, архив отвеченных `/p/{id}` в `scope=all` с проверкой ACL, `/tasks`, `/specs`, `/s/{slug}` с экранированием HTML и auth-gate).
- `.agents/skills/sdd-harness/step-02-spec.md`, `.agents/skills/sdd-harness/step-05-finalize-and-sync.md` -- правило полных Markdown-отчетов на ActionPage.

## Spec Change Log

<!-- Append-only -->

## Review Triage Log

<!-- Append-only -->
- 2026-12-07 (review loop #1, `blind+edge`): `intent_gap=0`, `bad_spec=0`, `patch=5 (medium: 3, low: 2)`, `defer=0`, `reject=0`.
  - `addressed_findings`:
    - H1 (`blind+edge`, medium, patch): безусловная проверка `ExposureActive` и зоны `confirmed`/`team` материала в `handleGetSpecHTML` (отозванный материал возвращает `404`, не обходится предзаполненным `spec.BodyText`).
    - H2 (`blind+edge`, medium, patch): `url.PathEscape(s.Slug)` в `/specs` и `url.PathUnescape` при `req.URL.RawPath != ""` до валидации `slug` (с запретом `/`, `\`, `..`) в `/s/{slug}`.
    - H3 (`blind+edge`, low-medium, patch): обработка ошибок `ListActionPages`/`ListTaskMessages` (500) и ленивый fallback `GetActionPage` в ACL-счетчиках `/tasks`.
    - H4 (`edge`, low, patch): `Cache-Control: no-store` на `GET /`, валидация UUID `filterTaskID` + баннер сброса фильтра задачи + `&amp;task_id=` в `/inbox`, пустое состояние в `specDetailPageTmpl`.
    - H5 (`blind+edge`, medium, patch): расширение `unified_hub_test.go` (JSON `GET /api/v1/inbox?scope=all`, `scope=waiting`, `workflow.Pending` -> `/review/...`, ACL-счетчики `Сообщений:`, `.tg-topnav` на всех 7 SSR-шаблонах, CSP/`no-store`, `/s/bad%2Fslug`, `/s/bad%2e%2eslug`, `RevokeMaterial` -> `404`).

## Verification Strategy

- `go test -race ./internal/api/...`:
  - `GET /` -> `302` на `/inbox`;
  - неавторизованные запросы `GET /tasks`, `GET /specs`, `GET /s/{slug}` рендерят `loginPageTmpl` без утечки данных;
  - `GET /inbox?scope=all` и `GET /api/v1/inbox?scope=all` показывают и открытые, и отвеченные `/p/{id}` (с бейджем статуса и без утечки `restricted`-страниц чужому актору), при этом `scope=mine` не включает отвеченные страницы;
  - `GET /tasks` отображает все задачи со ссылками на `/t/{task_id}`, `/inbox?scope=all&task_id=...`, `/review/{id}?snapshot=...` и ACL-безопасными счетчиками;
  - `GET /specs` и `GET /s/{slug}` отображают зарегистрированные спецификации и экранируют `<script>` в Markdown.
- `ctx agent spec validate --dir <wt> --change unified-ssr-hub` и `ctx agent check --dir <wt>` (`go vet` + `go test -race ./...`).

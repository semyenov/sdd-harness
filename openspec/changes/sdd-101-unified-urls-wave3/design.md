# Design: SDD-101 Единые канонические URL CTX Hub -- Волна 3

## 1. Архитектурный обзор и границы C3

Волна 3 переводит все генераторы браузерных ссылок (SSR-шаблоны, обработчики HTTP, клиентский JS, REST API, CLI, TUI, Streamable HTTP MCP и диспетчер уведомлений) на единый источник истины -- пакет `internal/contracts` (`internal/contracts/weburl.go`).

Изменения полностью укладываются в действующие C3-границы `openspec/architecture.yaml` без каких-либо правок манифеста:

| Компонент C3 | Пакеты | Роль в Волне 3 | Разрешенные импорты (уже в `architecture.yaml`) |
|--------------|--------|----------------|--------------------------------------------------|
| `contracts` | `internal/contracts` | Единые построители URL + новый stdlib-only хелпер `JoinBaseURL` и опциональное поле `ADR.WebURL` (`omitempty`) | только stdlib (leaf) |
| `store` | `internal/store` | Добавочные `omitempty` поля `WebURL` на `SpecRecord`, `ProposalRecord`, `SearchHit` (не персистируются в SQL, заполняются на границе API/MCP) | `contracts` |
| `contextpack` | `internal/contextpack` | Добавочное `omitempty` поле `MaterialItem.WebURL` и заполнение `web_url` для `Spec`, `ADRs` и сопоставленных материалов при сборке пакета | `contracts`, `openviking`, `store` |
| `notify` | `internal/notify` | Fail-closed валидация `NotificationEvent.WebURL` (запрет опасных схем, userinfo, open-redirect `//` и секретов/PII) | `contracts`, `security`, `store` |
| `mcp` | `internal/mcp` | `Options{PublicBaseURL}`, разрешение канонических URL через `store.Repository` + `contracts`, выдача `web_url` в инструментах MCP | `contextpack`, `contracts`, `openviking`, `security`, `service`, `store` |
| `api` | `internal/api`, `internal/api/views`, `internal/api/templates/ui` | Сайдбар, `POST /ui/repo`, все SSR-ссылки и `data-copy-url`, атрибуты `<main>`, JS (`30_sse_refresh.js`, `20_inbox_triage.js`, `10_cmdk.js`, `00_core.js`), REST API пути и SSE payload | `contracts`, `mcp`, `notify`, `store`, `web`, и др. |
| `ctxclient` | `internal/ctxclient` | Передача и чтение канонических URL из ответов хаба (`SpecRecord.WebURL`, `ProposalRecord.WebURL`), локальное вычисление scope для `ctx open` | `contracts`, `store`, `openspec`, и др. |
| `tui` | `internal/tui/inlinehelper` | Формирование канонических ссылок карточек через `contracts` / серверные канонические пути | `contracts`, `ctxclient`, `store` |
| `cmd-ctx` | `cmd/ctx` | Вывод единого браузерного URL в `page`, `mail`, `handoff`, `propose`, `spec get` (`spec_url`), `open`, `team decision`, `status` | `contracts`, `ctxclient`, `tui`, `store` |
| `cmd-ctx-serve` | `cmd/ctx-serve` | Чтение `CTX_PUBLIC_URL` и передача `PublicBaseURL` в `api.Dependencies` (для MCP и уведомлений) | `api`, `contracts`, `notify`, `store` |

Граница OpenViking AGPL-3.0 остается неизменной: немодифицированный контейнер доступен строго по HTTP/MCP, агенты никогда не пишут напрямую в `viking://resources/`, а все записи проходят через governance-слой `ctx-serve`.

---

## 2. Единый построитель абсолютных и относительных URL (`internal/contracts/weburl.go`)

В дополнение к функциям Волн 1 и 2 (`URLInbox`, `URLTeam`, `URLProjects`, `URLProject*`, `URLRepo*`, `URLGlobalSpec*`, `URLSpec`, `URLSpecRevision`, `URLADR`) в `internal/contracts/weburl.go` добавляется stdlib-only функция:

```go
// ValidateCanonicalRelativePath проверяет, что относительный путь (с опциональными query/fragment)
// безопасен для вставки в HTML/JSON/Location: начинается с одиночного "/", не содержит "//",
// обратных слэшей, управляющих символов и попыток обхода "..".
func ValidateCanonicalRelativePath(raw string) (string, error)

// JoinBaseURL безопасно объединяет опциональный базовый публичный URL хаба (http/https без userinfo)
// с валидным каноническим относительным путем (допускаются безопасные query и fragment).
// При пустом baseURL возвращает очищенный относительный путь.
// При невалидном baseURL (не http/https, пустой host, наличие userinfo, управляющие символы)
// или невалидном canonicalPath возвращает ("", err) в режиме fail-closed.
func JoinBaseURL(baseURL, canonicalPath string) (string, error)
```

Правила `JoinBaseURL`:
1. Проверяет `canonicalPath` через `ValidateCanonicalRelativePath`: обязателен префикс `/`, запрещены `//` в начале пути, `\`, символы `< 0x20` и `0x7f`, а также сегменты `..` в path-части (до `?`/`#`).
2. Если `strings.TrimSpace(baseURL) == ""`: возвращает `(canonicalPath, nil)`.
3. Разбирает `baseURL` через `url.Parse`:
   - `Scheme` MUST быть `http` или `https`;
   - `Host` MUST быть непустым;
   - `User` MUST быть `nil` (запрет встроенных учетных данных `user:pass` в URL);
   - `RawQuery` и `Fragment` у `baseURL` MUST быть пустыми;
   - хвостовой `/` у `baseURL` обрезается, после чего возвращается `trimmedBase + canonicalPath`.

---

## 3. Матрица владения и безопасный fallback для legacy-записей

В `internal/api/url_resolver.go` вводятся тонкие обертки с явным разрешенным fallback поверх существующих `resolve*CanonicalURL`, чтобы ни один обработчик SSR, REST API, SSE или уведомлений не собирал строковые пути вручную и никогда не паниковал на legacy-записях без `project_id` / `repo_slug`:

| Сущность | Канонический путь (`project` / `repo` известны и валидны) | Безопасный fallback (legacy / без проекта) |
|----------|-----------------------------------------------------------|--------------------------------------------|
| Задача | `/<project>/tasks/<ticket_or_uuid>` | `/tasks/<id>` (с `ValidateURLLeafIdentifier`) |
| Сообщение в треде | `/<project>/tasks/<ticket_or_uuid>#msg-<msg_id>` | `/tasks/<task_id>#msg-<msg_id>` |
| Handoff в треде | `/<project>/tasks/<ticket_or_uuid>#handoff-<handoff_id>` | `/tasks/<task_id>#handoff-<handoff_id>` |
| Страница действия | `/<project>/pages/<page_id>` | `/pages/<page_id>` |
| Согласование (Review) | `/<project>/reviews/<ticket_or_uuid>` (+ `?snapshot=...`) | `/reviews/<task_id>` (+ `?snapshot=...`) |
| Предложение | `/<project>/proposals/<proposal_id>` | `/proposals/<proposal_id>` |
| Спецификация (репозиторная) | `/<project>/<repo>/specs/<slug>` | `/specs/<slug>` (если `repo` отсутствует или невалиден) |
| Ревизия спецификации | `/<project>/<repo>/specs/<slug>/revisions/<rev>` | `/specs/<slug>/revisions/<rev>` |
| Спецификация (глобальная) | `/specs/<slug>` и `/specs/<slug>/revisions/<rev>` | `/specs/<slug>` |
| ADR платформенный | `/<project>/adrs/<id>` | `/adrs/<id>` |
| ADR сервисный | `/<project>/<repo>/adrs/<id>` | `/adrs/<id>` (или `/<project>/adrs/<id>` если проект валиден, а repo утерян) |

Хелперы в `internal/api/canonical_urls.go` (`CanonicalSpecURL`, `CanonicalSpecRevisionURL`, `CanonicalProjectArchitectureURL`, `CanonicalRepoArchitectureURL`, `CanonicalProjectTaskURL`) переписываются так, чтобы делегировать валидацию и сборку напрямую в `internal/contracts`, устраняя дублирование реестров зарезервированных сегментов (`reservedRootSegments` vs `contracts.IsReservedProjectSegment`).

---

## 4. Web UI, сайдбар, `POST /ui/repo` и кнопки `data-copy-url`

### 4.1. `NavShell`, сайдбар и хлебные крошки (`internal/api/page_templates.go`, `internal/api/views/types.go`, `internal/api/views/nav.templ`)

Структура `views.NavShell` (и `navShellView`) расширяется полями, вычисляемыми на сервере через `internal/contracts`:
- `ActiveProject string` -- валидированный `<project>` текущего scope (пусто в глобальном режиме).
- `ActiveRepoSlug string` -- валидированный `<repo>` текущего scope (пусто в глобальном и проектном режимах).
- `ScopePrefix string` -- `""` (глобальный режим), `"/<project>"` (проектный режим) или `"/<project>/<repo>"` (репозиторный режим).
- `ProjectPrefix string` -- `""` или `"/<project>"` (используется для проектных разделов вроде `timeline`, когда активен репозиторий).

Матрица ссылок сайдбара (`navSectionHrefForShell(shell, key)`):

| Раздел (`key`) | Глобальный режим (`ScopePrefix == ""`) | Проектный режим (`/<project>`) | Репозиторный режим (`/<project>/<repo>`) |
|----------------|----------------------------------------|--------------------------------|------------------------------------------|
| `inbox` | `/inbox` | `/inbox` | `/inbox` |
| `projects` | `/projects` | `/projects` | `/projects` |
| `team` | `/team` | `/team` | `/team` |
| `tasks` | `/tasks` | `/<project>/tasks` | `/<project>/<repo>/tasks` |
| `proposals` | `/proposals` | `/<project>/proposals` | `/<project>/<repo>/proposals` |
| `specs` | `/specs` | `/<project>/specs` | `/<project>/<repo>/specs` |
| `adrs` | `/adrs` | `/<project>/adrs` | `/<project>/<repo>/adrs` |
| `agents` | `/agents` | `/<project>/agents` | `/<project>/<repo>/agents` |
| `architecture` | `/architecture` | `/<project>/architecture` | `/<project>/<repo>/architecture` |
| `events` | `/events` | `/<project>/events` | `/<project>/<repo>/events` |
| `timeline` | `/timeline` | `/<project>/timeline` | `/<project>/timeline` (проектный раздел) |

- Хлебные крошки в `ContentHeader` (`nav.templ`) и кнопка возврата на детальных страницах (`adrs.templ`, `spec_detail.templ`, `proposal_detail.templ`, `thread.templ`, `action_page.templ`, `review_page.templ`) используют `navSectionHrefForShell(shell, section)`.
- Ссылка на каталог проектов `/projects` доступна в сайдбаре (раздел "Система") и всегда остается в корне.

### 4.2. Переключатель проекта/репозитория (`POST /ui/repo` в `internal/api/repo_scope.go`)

При отправке `POST /ui/repo` с параметрами `repo` и `return_to`:
1. Проходят существующие проверки аутентификации и CSRF (для cookie-сессии).
2. `return_to` валидируется в режиме fail-closed (`sanitizeRepoReturnTo`): отклоняются внешние URL, `//host`, схемы, `\`, `\r`, `\n`; при невалидном значении возврат идет на `/inbox`.
3. Из валидного `return_to` извлекается логический раздел (`inbox`, `projects`, `team`, `tasks`, `proposals`, `specs`, `adrs`, `agents`, `architecture`, `events`, `timeline`) -- как с плоских путей (`/tasks`), так и с иерархических (`/<old_project>/tasks`, `/<old_project>/<old_repo>/specs`, `/<old_project>/tasks/SDD-25` -> раздел `tasks`, `/<old_project>/pages/<id>` -> `inbox`, `/<old_project>/reviews/<key>` -> `inbox`).
4. По новому значению `repo`:
   - `""` / `"all"` -> новый scope глобальный (`ctx_repo` очищается); редирект `303 See Other` на глобальный путь раздела (`/tasks`, `/specs`, `/inbox`, и т.д.).
   - `"project:<proj>"` -> проверка `contracts.ValidateProjectSegment(proj)` и существования проекта; редирект `303 See Other` на проектный путь раздела (`/<proj>/<section>` или корень для глобальных `inbox`/`projects`/`team`; для неизвестного/зарезервированного проекта -- безопасный откат к глобальному разделу без open-redirect).
   - `"<repo_id>"` -> разрешение `(proj, repoSlug)` через `deps.Repo.GetRepository` + `contracts.ValidateProjectSegment`/`ValidateRepoSlug`; редирект `303 See Other` на `/<proj>/<repoSlug>/<section>` (для `timeline` -- `/<proj>/timeline`; для `inbox`/`projects`/`team` -- сохранение глобального пути).
5. Старый query-параметр `?repo=` всегда удаляется из итогового `Location`, безопасные фильтры списка (например `?status=active` при переходе со списка на список) сохраняются, заголовок `Cache-Control: no-store` выставляется всегда.

### 4.3. Сквозная замена ссылок на SSR-страницах и кнопка `data-copy-url`

1. **Карточки и списки:**
   - `tasks_page.go`: все ссылки на задачи формируются через `resolveTaskCanonicalURLWithFallback` (единый `/<project>/tasks/<ticket_or_uuid>` независимо от того, открыт `/tasks`, `/<project>/tasks` или `/<project>/<repo>/tasks`).
   - `specs_page.go`: все ссылки на спецификации, ревизии и связанные ADR (`URLSpec`, `URLSpecRevision`, `URLADR`) канонические.
   - `proposals_page.go` и `views/proposals.templ`: ссылки карточек предложений ведут на `item.URLPath` (`/<project>/proposals/<id>`), ссылки на открытую страницу согласования -- на `/<project>/pages/<id>`, ссылка на связанную задачу -- на `/<project>/tasks/<ticket_or_uuid>`, а редиректы после `POST /proposals/{id}/open-decision` и `POST /specs/{slug}/open-decision` ведут на канонический `/<project>/pages/<id>`.
   - `ui_adrs.go` и `views/adrs.templ`: список ADR (как на `/adrs`, так и на `/<project>/adrs` и `/<project>/<repo>/adrs`) и входящие/исходящие связи ADR (`OutgoingLinks`, `IncomingLinks`) используют канонические URL (`resolveADRCanonicalURLWithFallback`).
   - `events_page.go` и `timeline_page.go`: `classifyEventView` и рендер вех таймлайна используют канонический путь из `ev.Payload["web_url"]` / `page_path` / `thread_path` (с fallback-разрешением через хранилище по `entity_id`/`task_id`/`spec_id` -> `internal/contracts`).
   - `thread_page_view.go`, `views/thread.templ`, `routes_task_continuity.go`, `task_subscriptions.go`: вкладки вида (`ViewAllURL`, `ViewDocsURL`, `ViewMessagesURL`), ссылки на страницы действий, ревью, закрепленные спецификации (в т.ч. закрепленные ревизии `URLSpecRevision`), связанные ADR, а также POST-редиректы используют канонический URL задачи `/<project>/tasks/<ticket_or_uuid>`.
   - `action_pages_ssr.go`, `action_pages_respond.go`, `views/action_page.templ`: ссылки `ThreadPath`, `ReviewPath`, `SpecPath`, `ParentPath`, `LatestOpenPagePath` и редирект после ответа используют канонические URL.
   - `review_page.go`, `views/review_page.templ`: добавить `CanonicalPath` и `TaskPath` в `views.ReviewPageData`; ссылка "Тред задачи" ведет на `data.TaskPath` (`/<project>/tasks/<ticket_or_uuid>`).
   - `inbox_page.go`, `task_mail_inbox.go`, `agents_page.go`, `agent_leases.go`, `ui_search.go`, `ui_notifications.go`, `architecture_page.go`, `architecture_svg.go`: все `URLPath`, `Href`, `FullURL`, `TaskPath`, `WaitingPagePath` формируются через канонические резолверы (включая `resolveSemanticTarget` в `ui_search.go`, который разрешает спецификацию в `specBySlug` через `resolveSpecCanonicalURL`).
2. **Кнопка "Скопировать ссылку" (`data-copy-url`) на всех 6 детальных карточках:**
   - `spec_detail.templ`: `data-copy-url={ data.CanonicalPath }` (уже есть; сохраняем для head и pinned revision).
   - `proposal_detail.templ`: `data-copy-url={ data.CanonicalPath }` (`/<project>/proposals/<id>`).
   - `thread.templ`: `data-copy-url={ data.CanonicalPath }` (`/<project>/tasks/<ticket_or_uuid>`).
   - `action_page.templ`: `data-copy-url={ data.CanonicalPath }` (`/<project>/pages/<id>`).
   - `adrs.templ` (`adrPassport`): добавить кнопку `data-copy-url={ data.CanonicalPath }` (`/<project>/adrs/<id>` или `/<project>/<repo>/adrs/<id>`).
   - `review_page.templ` (aside блок согласования): добавить кнопку `data-copy-url={ data.CanonicalPath }` (`/<project>/reviews/<ticket_or_uuid>`, с сохранением `?snapshot=...` при наличии валидного снимка).

---

## 5. Устойчивый клиентский JavaScript (`internal/api/templates/ui/`)

### 5.1. Data-атрибуты на `<main>` (`internal/api/views/types.go`, `layout.templ`)

`LayoutConfig` получает поле `PageKind string` (значение по умолчанию выводится из `ActiveNav`, а для детальных страниц задач явно задается `"task_detail"`). Функция `mainStreamAttrs(shell, pageKind, disableHistory)` добавляет на `<main>`:
- `data-page-kind="<kind>"` (`inbox`, `tasks`, `task_detail`, `proposals`, `agents`, `events`, `timeline`, `specs`, `adrs`, `architecture`, `projects`, `team`, и т.д.);
- `data-scope-prefix="<prefix>"` (выставляется, только если `shell.ScopePrefix` непустой и прошел валидацию `internal/contracts`, например `/payments` или `/payments/ledger`);
- `data-project-prefix="<prefix>"` (выставляется, только если `shell.ProjectPrefix` непустой и валиден, например `/payments`).

### 5.2. `30_sse_refresh.js`

1. **Определение цели мягкого обновления через `data-page-kind`:**
   - Заменяем `SOFT_REFRESH_TARGETS` с ключами-путями на `SOFT_REFRESH_BY_KIND`:
     - `inbox` -> `#inbox-list-wrap`
     - `timeline` -> `#timeline-list-wrap`
     - `events` -> `#events-list-wrap`
     - `tasks` -> `#tasks-list-wrap`
     - `agents` -> `#agents-list-wrap`
     - `proposals` -> `#proposals-list-wrap`
     - `task_detail` -> `#task-live-region`
   - `getSoftRefreshTarget()` читает `(getStreamMainEl()?.getAttribute("data-page-kind") || "").trim().toLowerCase()` и проверяет наличие DOM-элемента селектора. Никаких проверок `window.location.pathname === "/tasks"` или `pathname.startsWith("/tasks/")` не остается.
2. **Канонические ссылки в `describeSSEEvent(rawData)`:**
   - Из `ev.payload` проверяются в приоритетном порядке поля: `web_url`, `url_path`, `page_path`, `thread_path`.
   - Найденный путь допускается ТОЛЬКО после проверки `isSafeCmdkHref(candidate)` (относительный путь того же origin, начинается с `/`, не `//`, без `\` и управляющих символов).
   - Если в legacy-событии поле отсутствует или не проходит `isSafeCmdkHref`, используется безопасный fallback (на `/inbox`, `/tasks`, `/proposals`, `/specs`, `/agents` с учетом безопасного `data-scope-prefix` или по `entity_id` с `encodeURIComponent`).
   - На сервере при вызове `AppendEvent` (`action_pages.go`, `action_pages_respond.go`, `task_mail_messages.go`, `handoffs.go`, `tasks.go`, `routes_proposals.go`, `routes_specs.go` / синке) в `payload["web_url"]` записывается канонический относительный путь.

### 5.3. `20_inbox_triage.js` и `10_cmdk.js`

1. Общий helper `resolveScopedNavHref(section)` (в `10_cmdk.js` / `00_core.js`, доступный для `20_inbox_triage.js`):
   - Читает `data-scope-prefix` и `data-project-prefix` с актуального `<main>` (`document.querySelector("main")`), проверяя их через `isSafeScopePrefix(prefix)` (регулярное выражение `^\/[a-z0-9][a-z0-9._-]{0,63}(\/[a-z0-9][a-z0-9._-]{0,63})?$`). При нарушении формата префикс отбрасывается (fail-closed -> `""`).
   - Глобальные разделы `inbox` -> `/inbox`, `projects` -> `/projects`, `team` -> `/team` всегда возвращают корневой путь.
   - Проектный раздел `timeline` -> `(projectPrefix || "") + "/timeline"`.
   - Проектно-репозиторные разделы (`tasks`, `proposals`, `specs`, `adrs`, `agents`, `architecture`, `events`) -> `(scopePrefix || "") + "/" + section`.
2. `20_inbox_triage.js`:
   - Хоткеи `g` + буква (`i`, `t`, `a`, `l`, `p`, `s`, `d`, `r`, `e`, `m`, `o` для `/projects`) вызывают `resolveScopedNavHref(...)` вместо захардкоженной таблицы путей.
3. `10_cmdk.js`:
   - `collectCmdkItems()` формирует группу "Разделы" и "Действия" через `resolveScopedNavHref(...)`, включая пункт "Проекты" (`/projects`).
   - Селектор ссылок на текущей странице обновляется с `.ctx-mail-item a[href^='/pages/']` на `.ctx-mail-item a[href*='/pages/']` (с обязательной проверкой `isSafeCmdkHref`), чтобы иерархические ссылки `/<project>/pages/<id>` попадали в палитру.
   - `fetchCmdkSearch(query)` передает `repo` из `data-active-scope` на `<main>` (если непустой), чтобы на иерархических страницах без cookie `ctx_repo` поиск Cmd+K фильтровался по активному scope URL и возвращал канонические `href`.

---

## 6. REST API, CLI, TUI, MCP и уведомления

### 6.1. REST API (`internal/api/`)

Сохраняется 100% обратная совместимость существующих полей OpenAPI 3.1; все пути заполняются каноническими значениями (с безопасным fallback для legacy-записей):
- `POST /api/v1/pages`, `GET /api/v1/pages/{id}`, `POST /api/v1/pages/{id}/close`, `POST /api/v1/proposals/{id}/decision-page`, `POST /api/v1/specs/{slug}/decision-page`: `page_path` -> `/<project>/pages/<id>`.
- `POST /api/v1/tasks/{id}/messages`: `thread_path` -> `/<project>/tasks/<ticket_or_uuid>`, `message_path` -> `/<project>/tasks/<ticket_or_uuid>#msg-<id>`, `action_page_url` -> `/<project>/pages/<page_id>`.
- `GET /api/v1/tasks/{id}/messages`: `review_path` -> `/<project>/reviews/<ticket_or_uuid>`, `messages[i].message_path` -> `/<project>/tasks/<ticket_or_uuid>#msg-<id>`.
- `GET /api/v1/inbox`: `items[i].url_path` -> канонический путь (`/<project>/pages/<id>`, `/<project>/reviews/<ticket_or_uuid>`, `/<project>/tasks/<ticket_or_uuid>#msg-<id>`, `/<project>/tasks/<ticket_or_uuid>#handoff-<id>`).
- `POST/GET /api/v1/tasks/{id}/handoffs*`: `thread_path` -> `/<project>/tasks/<ticket_or_uuid>#handoff-<id>`.
- `GET /api/v1/ui/notifications`: `items[i].href` -> канонический путь элемента входящих.
- `GET /api/v1/ui/search`: `next_inbox_item.href` и `groups[*].items[*].href` -> канонические пути.
- `GET /api/v1/specs`, `GET /api/v1/specs/{slug}`, `POST /api/v1/specs/{slug}/approve`: заполнять добавочное поле `SpecRecord.WebURL` (`json:"web_url,omitempty"`) каноническим путем `/<project>/<repo>/specs/<slug>` (или `/specs/<slug>` для глобальных).
- `POST/GET /api/v1/proposals*`: заполнять добавочное поле `ProposalRecord.WebURL` (`json:"web_url,omitempty"`) каноническим путем `/<project>/proposals/<id>`.
- `GET /api/v1/adrs*`: заполнять добавочное поле `contracts.ADR.WebURL` (`json:"web_url,omitempty"`) каноническим путем `/<project>/adrs/<id>` или `/<project>/<repo>/adrs/<id>`.

### 6.2. CLI и TUI (`cmd/ctx/`, `internal/ctxclient/`, `internal/tui/inlinehelper/`)

1. **`cmd/ctx/agent_page.go`, `agent_mail.go`, `agent_handoff.go`, `agent_journal.go`, `spec_proposal_cmd.go`, `agent_proposal_wait.go`, `team_decision.go`, `core_cmd.go`:**
   - `buildPageURL(baseURL, path)` делегирует в `contracts.JoinBaseURL(baseURL, path)` (fail-closed, без userinfo и open-redirect).
   - `ctx agent page` (`create`, `get`, `wait`, `list`), `ctx agent mail` (`send`, `inbox`, `thread`, `wait`), `ctx agent handoff`: используют канонические `page_path` / `thread_path` / `message_path` / `url_path` / `review_path`, возвращаемые REST API (для `page list` -- `p.WebURL` или канонический путь из API, а не `"/pages/" + p.ID`).
   - `ctx agent propose` / `ctx proposal create` / `ctx agent proposal wait`: используют `rec.WebURL` (если сервер его вернул), с fallback на `contracts.URLProjectProposal(rec.ProjectID, rec.ID)` -> `/proposals/<id>`.
   - `ctx agent spec get <slug>` (и `ctx spec get <slug>`):
     - в режиме `--json` возвращает объект, включающий все существующие поля `SpecRecord` плюс поле `spec_url` (полный канонический браузерный URL `JoinBaseURL(client.BaseURL, specPath)`, совпадающий с `data-copy-url` в Web UI);
     - в текстовом режиме выводит строку `Ссылка: <spec_url>` в заголовке карточки.
   - `ctx team decision` (`team_decision.go`): строит ссылку на `/<project>/reviews/<ticket_or_uuid>?snapshot=...` (используя `project_key`/`ticket_key` задачи через `contracts.URLProjectReview`, с безопасным fallback на `/reviews/<id>`).
   - `ctx open [section]` (`cmd/ctx/auth_doctor.go`):
     - расширяет список разделов: `inbox`, `projects`, `team` (глобальные, всегда в корне), `tasks`, `specs`, `proposals`, `adrs`, `architecture`, `agents`, `events`, `timeline`;
     - поддерживает опциональные флаги `--project`, `--repo`, `--all-repos`;
     - для scoped-разделов без `--all-repos` определяет текущий локальный контекст (`--repo` -> `ctxclient.ResolveRepoID(dir, "")` или `--project`) и строит канонический путь через `internal/contracts` (`/<project>/<repo>/<section>` или `/<project>/<section>`; для `timeline` -- `/<project>/timeline`), а если локальный репозиторий не задан или не проходит валидацию сегментов -- безопасно откатывается к глобальному разделу (`/<section>`).
2. **TUI (`internal/tui/inlinehelper/helper.go`):**
   - `canonicalReviewURL(item)` использует канонический `WebURL` из ответа API (`SpecRecord.WebURL`, `ProposalRecord.WebURL`) или строит путь через `contracts.URLSpec`/`contracts.URLProjectProposal` + `JoinBaseURL(baseURL, path)` с безопасным fallback на `/specs/<slug>` или `/proposals/<id>`.

### 6.3. MCP (`internal/mcp/server.go`, `cmd/ctx-serve/main.go`)

1. **Конфигурация базового публичного URL:**
   - В `cmd/ctx-serve/main.go` добавляется необязательная переменная окружения `CTX_PUBLIC_URL` (`PublicURL string env:"CTX_PUBLIC_URL"`).
   - При непустом `CTX_PUBLIC_URL` на старте `ctx-serve` валидирует URL через `contracts.JoinBaseURL(cfg.PublicURL, "/inbox")` (fail-closed: отклоняет userinfo, невалидную схему, непустой query/fragment).
   - `api.Dependencies.PublicBaseURL` передается в `sddmcp.NewHandlerWithOptions(repo, ov, scanner, sddmcp.Options{PublicBaseURL: deps.PublicBaseURL})` (существующая функция `sddmcp.NewHandler(repo, ov, scanner)` сохраняется как обертка с пустыми `Options` для обратной совместимости тестов).
2. **Поле `web_url` в ответах MCP-инструментов:**
   - `sdd_get_spec` (`getSpecOut`): добавляется `WebURL string json:"web_url,omitempty"`, вычисляемое из `sp` (`contracts.URLSpec` после разрешения `(project, repoSlug)` через `repo.GetRepository` + `contracts.JoinBaseURL(publicBaseURL, path)`).
   - `sdd_get_adr` (`getADROut` и `ADR.WebURL`): добавляется `WebURL string json:"web_url,omitempty"` на `getADROut` и `contracts.ADR`, вычисляемое через `contracts.URLADR` + `contracts.JoinBaseURL`.
   - `sdd_list_adrs`: каждому элементу `ADRs[i]` заполняется `WebURL` через `contracts.URLADR` + `contracts.JoinBaseURL`.
   - `sdd_get_context_pack`: заполняет `WebURL` у `pack.Spec`, у каждого `pack.ADRs[i]`, и у элементов `pack.Materials[i]` (если материал сопоставлен спецификации или ADR -- через `contracts.URLSpec`/`contracts.URLADR` + `JoinBaseURL`; при отсутствии публичного базового URL отдается канонический относительный путь).
   - `sdd_search_context`: каждому `SearchHit` при сопоставлении со спецификацией или ADR (по `VikingURI` или `SourceMaterialID`) заполняется `WebURL` через `contracts` + `JoinBaseURL`.

### 6.4. Исходящие уведомления (`internal/notify/dispatcher.go`, `internal/api/action_pages.go`)

1. В `internal/api/action_pages.go` при формировании `contracts.NotificationEvent` для уровней L1-L3:
   - Канонический путь страницы вычисляется через `resolveActionPageCanonicalURLWithFallback(ctx, deps.Repo, created)` (`/<project>/pages/<id>` или безопасный fallback `/pages/<id>`).
   - `ev.WebURL` формируется через `contracts.JoinBaseURL(deps.PublicBaseURL, canonicalPath)` (если `PublicBaseURL` не задан -- относительный `/<project>/pages/<id>`, если задан -- абсолютный `https://<host>/<project>/pages/<id>`), полностью совпадая с Web UI, CLI и MCP.
2. В `internal/notify/dispatcher.go`:
   - Сохраняется fail-closed сканирование секретов и PII в `ev.WebURL` через `d.Scanner.SanitizeForIngestion`.
   - Дополнительно `validateNotificationWebURL(safeURL)` в режиме fail-closed отклоняет непустые `WebURL`, содержащие недопустимую схему (`javascript:`, `data:`, `file:`), userinfo, open-redirect префикс `//`, обратные слэши или управляющие символы, возвращая ошибку и записывая `audit_event` с `decision="deny"` без логирования сырого значения URL.

---

## 7. Поведение при ошибках и неизвестном исходе

- **Невалидный `return_to` в `POST /ui/repo`:** игнорируется, выполняется редирект `303 See Other` на `/inbox` (или канонический путь выбранного scope), исключая open-redirect.
- **Невалидный `web_url` в SSE payload или в `data-scope-prefix`:** клиентский JS отвергает значение через `isSafeCmdkHref` / `isSafeScopePrefix` и использует безопасный относительный fallback без выброса исключений и без переходов на чужой origin.
- **Legacy-сущность без `project_id`/`repo_slug`:** серверный резолвер не паникует и не выдает `//...`, а возвращает валидированный плоский fallback (`/tasks/<id>`, `/pages/<id>`, `/specs/<slug>`, `/proposals/<id>`, `/adrs/<id>`, `/reviews/<id>`).
- **Секрет, PII или опасная схема в `NotificationEvent.WebURL`:** диспетчер уведомлений блокирует отправку fail-closed, не отправляет сообщение в A-Chat/OWA и не логирует сырой URL.
- **Недоступный или невалидный `CTX_PUBLIC_URL`:** `ctx-serve` завершает старт с явной ошибкой конфигурации; при пустом `CTX_PUBLIC_URL` MCP и уведомления безопасно возвращают канонические относительные пути.

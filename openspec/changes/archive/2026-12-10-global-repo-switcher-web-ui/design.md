# Design: Global Repository Switcher in Web UI Sidebar (`ctx_repo`)

## Architecture Overview

Решение полностью реализуется на чистом Go SSR (`net/http`, `internal/api`) и шаблонах `templ` (`internal/api/views`), сохраняя все архитектурные инварианты проекта.

### 1. Cookie Contract and Resolution Priority

Вводится константа `RepoCookieName = "ctx_repo"` и единый helper в `internal/api/repo_scope.go`:

```go
const RepoCookieName = "ctx_repo"

// resolveActiveRepo определяет активный repo_id для HTTP-запроса:
// 1. Явный query-параметр ?repo=<id> (имеет наивысший приоритет).
//    Специальное значение ?repo=all или ?repo= (при наличии ключа в query) трактуется как "Все репозитории" ("").
// 2. Cookie ctx_repo.
// 3. Пустая строка "" ("Все репозитории").
func resolveActiveRepo(req *http.Request) string
```

Нормализация: `strings.ToLower(strings.TrimSpace(val))`. Если значение равно `"all"` или `""`, возвращается `""`.

### 2. Endpoint `POST /ui/repo`

Регистрируется HTTP-обработчик `POST /ui/repo` (требует аутентификации и стандартной CSRF-проверки для cookie-сессий):

- Принимает form-поля:
  - `repo`: выбранный `repo_id` (или `""` / `"all"` для сброса в «Все репозитории»).
  - `return_to`: относительный путь возврата (валидируется через `sanitizeReturnTo` — только локальный путь, начинающийся с `/` и не `//`, fallback `/inbox`).
- Устанавливает cookie `ctx_repo`:
  - `Name: "ctx_repo"`
  - `Value: normalizedRepo` (если `""`, устанавливает `MaxAge: -1` для удаления cookie)
  - `Path: "/"`
  - `HttpOnly: false`
  - `SameSite: http.SameSiteLaxMode`
  - `Secure: isSecureRequest(req)`
  - `MaxAge: 30 * 24 * 3600` (30 дней при непустом значении)
- Очищает параметр `repo` из query-строки `return_to`, чтобы старый `?repo=...` в URL не перекрывал только что выбранный репозиторий.
- Отвечает `303 See Other` на очищенный `return_to`.

### 3. Sidebar Switcher UI (`NavShell` + `nav.templ`)

Расширяются структуры `navShellView` (`internal/api/page_templates.go`) и `views.NavShell` (`internal/api/views/types.go`):

```go
type RepoOption struct {
    RepoID      string
    DisplayName string
}
```

В `NavShell` добавляются поля:
- `ActiveRepo string`
- `RepoOptions []RepoOption`
- `CurrentPath string` (для hidden input `return_to` в форме переключателя)

В `internal/api/views/nav.templ` внутри `<aside class="tg-sidebar">` сразу под шапкой бренда `CTX` и перед `<nav aria-label="Разделы">` рендерится компактный блок переключателя:
- `<form method="post" action="/ui/repo" hx-boost="false">`
- `<input type="hidden" name="csrf_token" value={ shell.CSRFToken }/>`
- `<input type="hidden" name="return_to" value={ shell.CurrentPath }/>`
- `<select name="repo" aria-label="Репозиторий" onchange="this.form.submit()">` с опцией `<option value="">Все репозитории</option>` и опциями из `shell.RepoOptions` (с `selected` для `shell.ActiveRepo`).
- Если `len(shell.RepoOptions) == 0`, блок переключателя может не рендериться или отображать неактивное состояние «Все репозитории».
- Форма использует `hx-boost="false"`, чтобы переключение гарантированно выполняло полную перезагрузку страницы и обновляло сайдбар, счётчики и основной контент.

### 4. NavShell Counters Scoping (`buildNavShell`)

`buildNavShellForAuth` / `buildNavShell` в `internal/api/page_templates.go` получают `activeRepo string` (через `navShellOpts.ActiveRepo` и helper `buildNavShellForRequest(ctx, repo, res, req, opts...)`):

- Загружают `RepoOptions` из `repo.ListRepositories(ctx)` (отсортированный по `RepoID`).
- `InboxCount`: считается через `buildUnifiedInbox` с фильтрацией по `activeRepo`.
- `ProposalsCount`: считается только по proposals, относящимся к `activeRepo` (если `activeRepo != ""`).
- `AgentsCount` / `AgentsState`: считается только по активным `AgentLease`, относящимся к `activeRepo` (если `activeRepo != ""`).

### 5. Cross-Cutting Page Isolation Rules

Единый helper-набор сопоставления сущностей с `repo_id` (когда `activeRepo != ""`):

| Страница | Источник привязки к `repo_id` | Поведение при `activeRepo == ""` |
|---|---|---|
| `/inbox` | Связанная задача (`ListTaskRepositories`) или `repo_id` в метаданных / proposal / action page | Все элементы + компактный бейдж `repo_id` на карточке |
| `/tasks` | `ListTaskRepositories(ctx, task.ID)` содержит `activeRepo` | Все задачи + компактный бейдж `repo_id` на карточке |
| `/proposals` | Привязанная задача (`ListTaskRepositories`) или префикс `repos/<repo_id>/` в `ExternalKey` / `VikingURI` / целевых путях | Все предложения + компактный бейдж `repo_id` |
| `/specs`, `/specs/{slug}` | `spec.RepoName == activeRepo` (единый `resolveActiveRepo(req)` вместо только `?repo=`) | Все спецификации + компактный бейдж `repo_id` |
| `/agents` | Связанная задача (`ListTaskRepositories`) или совпадение `repo_id` в `WorktreeKey` / `Branch` | Все агенты + компактный бейдж `repo_id` |
| `/architecture` | Существующая логика фокуса на `activeRepo` и его зависимостях, но через `resolveActiveRepo(req)` | Вся карта архитектуры |
| `/timeline` | Связанная задача (`ListTaskRepositories`) или `repo_id` события | Все события + компактный бейдж `repo_id` |
| `/events` | Связанная задача (`ListTaskRepositories`) или `repo_id` в полях/метаданных `AuditEvent` | Все события + компактный бейдж `repo_id` |
| `/team` | **Глобальная страница** — фильтрация по `activeRepo` НЕ применяется | Все участники команды (без изменений) |

### 6. Compact Repo Badge in "All Repositories" Mode

В режиме «Все репозитории» (`activeRepo == ""`) на рабочих страницах (`/inbox`, `/tasks`, `/proposals`, `/specs`, `/agents`, `/timeline`, `/events`) карточки и строки с известным `repo_id` отображают компактный бейдж (например, `<span class="... font-mono text-[10.5px]">service-a</span>`), позволяющий мгновенно различать сущности из разных репозиториев. При выбранном конкретном репозитории (`activeRepo != ""`) избыточный бейдж того же репозитория может скрываться или оставаться опциональным, не загромождая карточку.

### 7. Security & Verification

- `POST /ui/repo` защищён CSRF-проверкой (как остальные POST-маршруты Web UI) и валидацией `return_to` против open redirect.
- Cookie `ctx_repo` содержит только несекретный идентификатор репозитория (`repo_id`), поэтому `HttpOnly=false` безопасно и позволяет клиентским скриптам (например, SSE/UI-улучшениям) при необходимости читать текущий контекст.
- Все сценарии OpenSpec покрываются unit/integration HTTP-тестами в `internal/api/global_repo_switcher_test.go`.

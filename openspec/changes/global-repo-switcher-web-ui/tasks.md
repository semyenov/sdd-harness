# Tasks: Global Repository Switcher in Web UI Sidebar (`ctx_repo`)

## 1. Core Repo Scope & Cookie Endpoint

- [ ] 1.1 Создать `internal/api/repo_scope.go` с константой `RepoCookieName = "ctx_repo"`, функцией `resolveActiveRepo(req *http.Request) string` (приоритет `?repo=` над cookie `ctx_repo`, нормализация `"all"` -> `""`), безопасной очисткой `return_to` и helper-функциями определения принадлежности сущностей (task, proposal, lease, event) к `repo_id`.
- [ ] 1.2 Добавить обработчик `POST /ui/repo` в роутер (`internal/api/router.go` / `internal/api/repo_scope.go`): аутентификация, CSRF-проверка, установка/удаление cookie `ctx_repo` (`Path=/`, `HttpOnly=false`, `SameSite=Lax`), редирект `303 See Other` на очищенный `return_to`.

## 2. Sidebar Switcher & NavShell Counters

- [ ] 2.1 Расширить `views.NavShell` (`internal/api/views/types.go`) и `navShellView` / `navShellOpts` (`internal/api/page_templates.go`) полями `ActiveRepo`, `RepoOptions`, `CurrentPath`.
- [ ] 2.2 Обновить `buildNavShell` / `buildNavShellForAuth` в `internal/api/page_templates.go` для загрузки списка репозиториев (`ListRepositories`) и фильтрации счётчиков `InboxCount`, `ProposalsCount`, `AgentsCount` по `ActiveRepo`.
- [ ] 2.3 Добавить форму переключателя репозитория в `internal/api/views/nav.templ` (под логотипом `CTX`, `POST /ui/repo`, опция «Все репозитории» + список репозиториев) и перегенерировать `*_templ.go`.

## 3. Cross-Cutting Page Isolation & Repo Badges

- [ ] 3.1 Обновить `internal/api/inbox_page.go` (и шаблон `inbox.html` / view): фильтрация по `resolveActiveRepo(req)`, отображение компактного бейджа репо в режиме «Все репозитории».
- [ ] 3.2 Обновить `internal/api/tasks_page.go` и `internal/api/views/tasks.templ`: фильтрация задач по `ListTaskRepositories`, отображение компактного бейджа репо в режиме «Все репозитории».
- [ ] 3.3 Обновить `internal/api/proposals_page.go` и `internal/api/views/proposals.templ`: фильтрация предложений по активному репо, отображение компактного бейджа репо в режиме «Все репозитории».
- [ ] 3.4 Обновить `internal/api/specs_page.go`: заменить чтение `req.URL.Query().Get("repo")` на `resolveActiveRepo(req)` для `/specs` и `/specs/{slug}`, сохранив приоритет `?repo=`.
- [ ] 3.5 Обновить `internal/api/agents_page.go` и `internal/api/views/agents.templ`: фильтрация активных агентов по активному репо, отображение компактного бейджа репо в режиме «Все репозитории».
- [ ] 3.6 Обновить `internal/api/architecture_page.go`: заменить чтение `req.URL.Query().Get("repo")` на `resolveActiveRepo(req)`.
- [ ] 3.7 Обновить `internal/api/timeline_page.go` и `internal/api/views/timeline.templ`: фильтрация событий таймлайна по активному репо, отображение компактного бейджа репо в режиме «Все репозитории».
- [ ] 3.8 Обновить `internal/api/events_page.go` и `internal/api/views/events.templ`: фильтрация ленты событий по активному репо, отображение компактного бейджа репо в режиме «Все репозитории».
- [ ] 3.9 Убедиться, что `internal/api/team_page.go` остаётся глобальным (не фильтрует участников по `ctx_repo`), но рендерит сайдбар с текущим `ActiveRepo`.

## 4. Verification & Tests

- [ ] 4.1 Написать автотесты `internal/api/global_repo_switcher_test.go`, покрывающие каждый `Scenario:` из спецификации (установка/сброс `ctx_repo`, приоритет `?repo=`, сквозная фильтрация всех рабочих страниц и счётчика `Входящие`, компактный бейдж в режиме «Все репозитории», глобальность `/team`, защита `return_to` от open redirect).
- [ ] 4.2 Прогнать `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) и `ctx agent arch check --dir .`.

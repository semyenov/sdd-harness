# Tasks: Единая Go SSR страница обзора (`unified-ssr-hub`)

- [x] 1. Включить отвеченные `ActionPage` в `buildUnifiedInbox` для `scope=all` (с соблюдением ACL и сохранением `scope=mine|waiting` только для открытых) и добавить `ResponseSummary` в `internal/api/task_mail.go` и `internal/api/inbox_page.go`.
- [x] 2. Добавить маршруты и обработчики `GET /` (редирект на `/inbox`), `GET /tasks`, `GET /specs` и `GET /s/{slug}` (с auth-before-DB, ACL-счетчиками и безопасным рендером Markdown) в `internal/api/inbox_page.go`.
- [x] 3. Добавить общую компактную верхнюю навигацию `.tg-topnav` во все Go SSR шаблоны и новые шаблоны `tasksPageTmpl`, `specsPageTmpl`, `specDetailPageTmpl` в `internal/api/page_templates.go`.
- [x] 4. Закрепить требование полных структурированных Markdown-отчетов на ActionPage чекпоинтов в `.agents/skills/sdd-harness/step-02-spec.md` и `.agents/skills/sdd-harness/step-05-finalize-and-sync.md`.
- [x] 5. Написать автоматизированные тесты в `internal/api/unified_hub_test.go` на все сценарии дельта-спецификации и прогнать `ctx agent check` и `ctx agent spec validate`.

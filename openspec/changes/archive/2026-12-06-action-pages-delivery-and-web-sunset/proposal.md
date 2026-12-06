# Proposal: Автодоставка ответов со страниц действий в чат и удаление legacy Web-панели (`action-pages-delivery-and-web-sunset`)

## Why

Одноразовые страницы действий в стиле `telegra.ph` (`/p/{id}` и `/review/{id}`) уже работают на чистом Go внутри `control-plane`, но остаются две проблемы:
1. После нажатия кнопки в браузере человеку приходится вручную возвращаться в чат и писать «выбрал», чтобы агент прочитал решение через `ctx agent page get`.
2. В репозитории все еще хранится и собирается legacy SPA Web-панель (`ui/web/` на React/Vite/Bun), ее Docker-стадии (`web-builder`, `web-stage-fast`), серверная раздача (`web_static.go`), команда `ctx web` и упоминания Web Portal в CLI/навыках.

## What Changes

### Часть A: Автодоставка выбора со страниц действий и ревью в открытую сессию чата
- Добавить события `EventActionPageResponded ("action_page.responded")` и `EventWorkflowDecisionRecorded ("workflow.decision_recorded")` в `internal/contracts/contracts.go` и публиковать их через `Repo.AppendEvent` при успешной записи ответа в `POST /p/{id}/respond` и при подтверждении решения в `POST /api/v1/tasks/{id}/workflow/decision/confirm` и `POST /api/v1/tasks/{id}/workflow/decision` (только метаданные: ID, актор, выбранные ключи, SHA/ревизия — без сырых комментариев, секретов и PII).
- Добавить команду `ctx agent page wait --id <uuid> [--timeout 10m]` (разрешенную в `PolicyEngine` во всех фазах SDD):
  - сначала проверяет `GET /api/v1/pages/{id}` (если уже `answered` — сразу печатает JSON и завершается с кодом `0`),
  - иначе подключается к SSE `GET /api/v1/events` (`Recovery-Version: recovery.v1`, с корректным сохранением заголовка `Stream-Epoch` и перепроверкой `GET /api/v1/pages/{id}` при каждом переподключении), дожидается `action_page.responded` для нужного `id`, забирает полный ответ через `GET /api/v1/pages/{id}` и печатает JSON `{page, page_path, page_url}` (что в клиентах с фоновыми задачами вроде `agy` автоматически будит текущую сессию чата сразу после клика в браузере).
- Расширить `harnessd` (`ApplyEventEffectsDurably` и `Engine.handleBeforeTurn`): обрабатывать `action_page.responded` и `workflow.decision_recorded` в отдельной ограниченной очереди уведомлений на `SessionBinding` (не затирая `PendingDelta`), инжектируя краткую строку-уведомление на `BeforeTurn` (для `codex`, `pi-go` и фоллбека при истечении `wait`).
- Обновить навык `.agents/skills/sdd-harness/` (`SKILL.md`, `step-01-brief-and-route.md`, `team-task-chat.md`): описать цикл `ctx agent page create` -> фоновый `ctx agent page wait` -> отправка ссылки -> автоматическое продолжение по ответу.

### Часть B: Полное удаление legacy Web-панели (`ui/web/`)
- Удалить каталог `ui/web/`, серверную раздачу SPA (`internal/api/web_static.go`, `internal/api/web_static_test.go`), поле `Dependencies.WebUI`, `CONTROL_PLANE_WEB_DIST_DIR` / `WebDistDir` в `cmd/control-plane/main.go`.
- Сохранить `internal/api/auth_session.go`, `POST/DELETE /api/v1/auth/session`, `GET /api/v1/me`, `WebSessionTTL` и `SecureCookies` для аутентификации браузера на `/p/{id}` и `/review/{id}`.
- Удалить команду `ctx web`, пункт меню `"web"` в `internal/tui/inlinehelper`, поле `WebUIURL` / строку `Web Portal:` в `ctxclient/brief.go` и `cmd/ctx/main.go`.
- Очистить `Makefile` (убрать `web-install`, `web-build`, `web-stage-fast`, `web-test`, `web-dev` и убрать `web-test` из `check:`, `web-stage-fast` из `reload-cp`/`up-local`/`up-full-fast`), все `deploy/docker/Dockerfile.control-plane*` (убрать стадию `web-builder` и `/var/lib/sdd/web`), `.dockerignore`, `.gitignore`, `AGENTS.md` и `.agents/skills/sdd-verify/SKILL.md`.
- Снять устаревшие требования `team-web-ui` и `fast-docker-web-ui` и раздачу SPA в `team-context-hub`.

## Boundaries & Constraints

- **Always:**
  - Передавать в SSE `action_page.responded` и `workflow.decision_recorded` и в `BeforeTurn`-уведомления только безопасные метаданные (ID, актор, выбранные ключи, SHA/ревизия) — никогда сырые комментарии, секреты, токены или PII.
  - Сохранять `sdd_session` cookie-аутентификацию, CSRF, Ed25519-подпись на `/review/{id}` и работу `GET/POST /p/{id}` без SPA.
  - Не трогать `WebUI` в `internal/sources/confluence/client.go` (это поле Confluence API `_links.webui`) и не менять OpenTUI (`ui/opentui/`).
  - Не ломать существующую семантику `recovery.v1` SSE и курсора `harnessd`.
- **Ask First:**
  - Изменение прав доступа или перевод `ctx approve` / `ctx unlock` на браузерные страницы.
  - Прямая запись сообщений из `control-plane` во внешние API конкретных IDE/CLI-клиентов.
- **Never:**
  - Не использовать хакерскую инъекцию ввода в чужой TTY.
  - Не логировать сырой текст комментариев, секреты или токены в `events`, `audit_events` или `InjectContext`.
  - Не возвращать Node/Bun/Vite зависимости в `control-plane`.

## Non-Goals

- Прямой push в проприетарные HTTP/TTY API сторонних клиентов из `control-plane` (доставка идет через стандартный SSE `recovery.v1` + `ctx agent page wait` + `harnessd` `BeforeTurn`).
- Изменения в `ui/opentui/` или `internal/tui/workbench/`.

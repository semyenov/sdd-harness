# Proposal: Одноразовые страницы действий в стиле Telegra.ph (`action-pages`)

## Why

Полноценная SPA Web-панель (`ui/web/` с сайдбаром, фильтрами и отдельными экранами) избыточна для повседневного диалога с ИИ-агентом и требует поддержки отдельного Node/Bun/Vite стека. На практике пользователю в чате агента нужна не панель управления, а быстрый и понятный способ прочитать структурированный материал (постановку, diff, варианты решения, источники с SHA) и сделать явный человеческий выбор на одной чистой странице — по модели `telegra.ph`, где открывается один сфокусированный документ без навигационного шума.

## What Changes

- Добавить в `control-plane` движок неизменяемых страниц действий (`ActionPage`):
  - HTTP API (Huma v2): `POST /api/v1/pages`, `GET /api/v1/pages/{id}`, `GET /api/v1/pages` с привязкой к `task_id` (опционально), fail-closed проверкой `Scanner.SanitizeForIngestion`, проверкой привязанных `sources` (`material_id` + `blob_sha256`) и вычислением канонического `content_sha256`.
  - Чистые Go HTML-маршруты (без Node/Bun/Vite/React): `GET /p/{id}` и `POST /p/{id}/respond` с редакционной типографикой в стиле `telegra.ph`, безопасным рендером Markdown через `goldmark` (сырой HTML экранируется), блоком проверенных источников и выбором пользователя (`single`, `multi`, `confirm`) с опциональным комментарием.
  - Перенести рендер браузерного подтверждения командных решений `GET /review/{id}?snapshot=<sha256>` на тот же чистый Go-шаблон с сохранением WebCrypto `Ed25519` (`IndexedDB` `sdd-reviewer-keys`) и существующего контракта `POST /api/v1/tasks/{id}/workflow/decision/confirm`.
- Добавить в CLI группу команд `ctx agent page` (`create`, `get`, `list`) с поддержкой однострочных аргументов и `--input-file` для работы во всех фазах SDD.
- Зарезервировать префиксы `/p` и `/review` в `control-plane` от перехвата SPA-fallback, чтобы страницы работали даже без собранного `ui/web/dist`.

## Boundaries & Constraints

- **Always:**
  - Хранить и рендерить каждую страницу как неизменяемый снимок с `content_sha256`; проверять совпадение `content_sha256` при записи ответа.
  - Прогонять весь контент страницы и комментарий пользователя через `Scanner.SanitizeForIngestion` в режиме fail-closed (секреты и несанитизированные PII блокируются).
  - Требовать для `POST /p/{id}/respond` браузерную HttpOnly-cookie сессию (`sdd_session`) + валидный CSRF-токен и роль выше `viewer`; Bearer-only агент не может подделать ответ человека.
  - Сохранять криптографическую Ed25519-проверку и совместимость ключей `sdd-reviewer-keys` для `/review/{id}`.
  - Использовать чистый Go (`html/template` + `goldmark` без `html.WithUnsafe()`) без добавления новых JS-фреймворков или Node/Bun зависимостей.
- **Ask First:**
  - Удаление legacy SPA `ui/web/`, целей `web-*` в `Makefile` и снятие возможностей `team-web-ui` / `fast-docker-web-ui` (вынесено в отдельный этап 2).
  - Изменение схемы авторизации (`sdd_session` / `POST /api/v1/auth/session`) или прав ролей (`admin`/`member`/`viewer`).
  - Автоматический перевод прочих governance-ворот (`proposal approve`, `spec approve`, `ctx unlock`) на `/p/{id}` в рамках этого изменения.
- **Never:**
  - Не рендерить сырой HTML из Markdown или комментариев без экранирования (XSS).
  - Не сохранять токены или секреты в `localStorage` / `sessionStorage` и не логировать сырой контент страниц или комментарии в `audit_events`.
  - Не принимать ответ человека на `/p/{id}/respond` по агентскому Bearer-токену без cookie-сессии и CSRF.
  - Не разрешать агенту редактировать содержимое страницы после ее публикации.

## Non-Goals

- Физическое удаление `ui/web/`, `team-web-ui` и `fast-docker-web-ui` (этап 2 после обкатки страниц действий).
- Изменения в Go TUI (`internal/tui/workbench`) или OpenTUI (`ui/opentui`).
- Публичный неавторизованный доступ к страницам из интернета без учетной записи `control-plane`.
- Замена существующих операторских CLI-команд `ctx approve`, `ctx reject`, `ctx unlock`.

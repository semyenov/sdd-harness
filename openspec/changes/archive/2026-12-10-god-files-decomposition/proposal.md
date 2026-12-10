# Proposal: Декомпозиция god-files (>1000 строк) и модуляризация internal/harness

## Why

В кодовой базе накопились крупные ручные production-файлы объемом свыше 1000 строк и перегруженный пакет `internal/harness` (29 production-файлов, 10+ тыс. строк в одном пакете без четкой группировки по подсистемам):

- `internal/api/templates/ui_enhance.js` — 3365 строк (единый JS-монолит, объединяющий тему, навигацию, Command Palette, клавиатурный триаж Inbox, SSE/soft-refresh, scrollspy, composer тредов, inline-аннотации, вкладки документов, pan/zoom, tooltips и Notification Center).
- `internal/api/thread_page.go` — 1148 строк (HTTP-обработчики, сборка view-модели, форматирование статусов/меток, построение дерева сообщений и таймлайна).
- `internal/contextpack/pack.go` — 1145 строк (сборка context pack, U-shaped сортировка, выбор тиров, C4/L1-архитектурный рендер).
- `internal/harness/recovery_cursor.go` — 1099 строк (персистенция курсора/снапшота, применение эффектов событий, форматирование уведомлений, обработка SSE-фреймов и recovery-handoff).
- `internal/api/decision_actions.go` — 1090 строк (core-логика approve/reject для specs/proposals, открытие action pages, Huma-роуты и HTML-обработчики страниц предложений).
- `internal/api/server.go` — 1007 строк (инициализация роутера, аутентификация и inline-регистрация Huma-роутов для actors, specs, search, context-pack, proposals, sources, admissions и audit).

Крупные файлы и плоская структура `internal/harness` усложняют ревью, провоцируют конфликты при параллельной работе агентов, повышают риск регрессий и мешают локальной навигации по коду.

## What Changes

1. **Декомпозиция `internal/api/templates/ui_enhance.js` (3365 строк)** на независимые ES5/vanilla-JS модули в `internal/api/templates/ui/` с детерминированной конкатенацией в чистом Go через `go:embed` в `internal/api/ui_assets.go` (без Node.js, бандлеров и SPA). Публичный версионированный URL `/assets/ui_enhance.<hash>.js`, поведение в браузере и все существующие контракты (включая запрет `innerHTML` и хранение токенов) сохраняются без изменений.
2. **Декомпозиция `internal/api/thread_page.go` (1148 строк)** на логические файлы в пакете `internal/api`: HTTP-обработчики (`thread_page.go`), сборка view-модели (`thread_page_view.go`) и построение таймлайна/дерева сообщений и вспомогательных меток (`thread_page_timeline.go`).
3. **Декомпозиция `internal/api/decision_actions.go` (1090 строк)** на core-операции и action pages (`decision_actions.go`), Huma-роуты решений (`decision_routes.go`) и HTML-страницы предложений (`proposals_page.go`).
4. **Декомпозиция `internal/api/server.go` (1007 строк)** путем выноса Huma-роутов в тематические файлы (`routes_specs.go`, `routes_search.go`, `routes_proposals.go`, `routes_sources.go`, `routes_audit.go`), оставив в `server.go` `Dependencies`, `NewRouter` и аутентификацию.
5. **Декомпозиция `internal/contextpack/pack.go` (1145 строк)** путем выноса U-shaped сортировки/тиров (`pack_ordering.go`) и C4/L1-архитектурного обзора (`pack_arch_l1.go`).
6. **Декомпозиция `internal/harness/recovery_cursor.go` (1099 строк) и модуляризация `internal/harness`**:
   - Разделение `recovery_cursor.go` на хранение курсора/снапшота (`recovery_cursor.go`), форматирование уведомлений (`recovery_notices.go`) и обработку SSE/recovery-потока (`recovery_stream.go`).
   - Структурная модуляризация `internal/harness` с выделением самодостаточных внутренних подпакетов (`internal/harness/notice` для чистого форматирования уведомлений и санитизации токенов, `internal/harness/cursor` для моделей и файловой персистенции чекпоинтов) без разрыва публичного API пакета `internal/harness` и без циклических импортов.

## Capabilities

### New Capabilities

- `god-files-decomposition`: Структурные требования к размеру ручных production-файлов (< 1000 строк для всех декомпозированных файлов), чистой Go-сборке `ui_enhance.js` через `go:embed` и модульной организации `internal/harness` с полным сохранением поведения.

### Modified Capabilities

- Нет изменений внешних HTTP/CLI/MCP-контрактов; все существующие OpenSpec-спецификации и тесты должны проходить без ослабления проверок.

## Impact

- Затронутые пакеты: `internal/api`, `internal/api/templates/ui/`, `internal/contextpack`, `internal/harness` (и новые внутренние подпакеты `internal/harness/notice`, `internal/harness/cursor`).
- Не затронуты: сгенерированные файлы (`client_gen.go`, `*_templ.go`, `icon_data.go`, `icon_defs.go`), схема PostgreSQL, REST/OpenAPI контракты, CLI-команды и внешний формат `/assets/ui_enhance.<hash>.js`.
- Тесты, читающие `templates/ui_enhance.js` напрямую с диска, будут обновлены для чтения собранного бандла через общий helper `uiEnhanceJS` / `uiAssets`, чтобы проверялся реальный отдаваемый браузеру JS.

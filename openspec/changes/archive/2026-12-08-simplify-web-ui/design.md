# Design: Упрощение Web UI (simplify-web-ui)

## Architecture & Decisions

### 1. Верхняя навигация без JS-фреймворков (`page_templates.go`, `styles.css`, `ui_enhance.js`)
- В `hubTopNavHTML()` блок `.tg-topnav-links` оставляет 4 главных пункта:
  - `#tg-nav-inbox` (`/inbox`, `Входящие`)
  - `/tasks` (`Задачи`)
  - `/specs` (`Спецификации`)
  - `#tg-nav-agents` (`/agents`, `Агенты` — сохраняет живые бейджи `data-count`/`data-agents-state`)
- Сразу рядом в `.tg-topnav-left` добавляется `<details class="tg-nav-more">` (сохраняется внутри `<header class="tg-topbar-wrap">`, что совместимо со всеми тестами заголовка):
  - `<summary class="tg-nav-more-btn">` с текстом `Еще` (и `data-count` от `shell.ProposalsCount` или `class="active"`, если активна одна из вложенных страниц: `proposals`, `architecture`, `events`, `team`).
  - `<div class="tg-nav-more-menu" hx-boost="true">` со ссылками:
    - `#tg-nav-proposals` (`/proposals`, `Предложения`)
    - `/architecture` (`Архитектура`)
    - `/events` (`События`)
    - `/team` (`Команда`)
- В `styles.css`:
  - Убираем `overflow: hidden;` у `.tg-topnav` (сохраняя `max-width: 1240px; flex-wrap: nowrap;`).
  - Стилизуем `.tg-nav-more` (`position: relative; flex-shrink: 0;`) и `.tg-nav-more-menu` (`position: absolute; top: calc(100% + 6px); left: 0; min-width: 190px; z-index: 40;`).
- В `ui_enhance.js`:
  - Добавляем `/architecture` (`g r · /architecture`) в `collectCmdkItems()` и поддержку `g r` в обработчике клавиатуры.
  - Закрываем открытый `<details.tg-nav-more>` по клику вне элемента, по `Esc` и после навигации.
  - В `syncNavCountersFromHTML()` синхронизируем `data-count` и на `.tg-nav-more-btn` от `#tg-nav-proposals`.

### 2. Стриппинг YAML frontmatter на этапе рендера (`action_page_sections.go`, `thread_page.go`)
- `ContentSHA256` чекпоинтов считается по сырому `BodyMarkdown` при создании, поэтому БД и `internal/ctxclient/checkpoint.go` не изменяются.
- В `internal/api/action_page_sections.go` добавляется хелпер `extractLeadingProposalFrontmatter(raw string) (metaHTML template.HTML, cleaned string)`:
  - Поддерживает 2 формы:
    1. Fenced-блок ```` ```yaml\n---\n...\n---\n``` ```` (генерируется `wrapYAMLFrontmatterForMarkdown`), который может идти в начале секции или сразу после `## Документ: proposal.md`.
    2. Сырой frontmatter `---\n...\n---` в начале документа или сразу после `## Документ: proposal.md`.
  - Извлекает поля `wave`, `depends_on`, `owned_paths` и формирует компактную HTML-строку `<div class="tg-doc-meta-strip">...</div>` (например: `Волна 1 · Зависит от: ... · Затрагивает 5 путей`).
  - Возвращает очищенный Markdown без YAML-блока.
- Вызывается в `splitActionPageDocumentSections()` для каждой секции и в `thread_page.go` перед `renderSafeMarkdown` для `TaskPages`.

### 3. Облегчение страниц (`inbox.html`, `specs.html`, `spec_detail.html`, `architecture.html`, `architecture_page.go`, `login.html`, `proposals.html`, `tasks.html`)
- **`/inbox`:** в зоне `ActionItems` скрываем `StatusLabel`, если это просто «Открыт» (сама зона уже говорит «Требуют действия сейчас»), скрываем `AudienceLabel`, если не `.IsRestricted`, и переводим тип/задачу в спокойный `.tg-muted-meta` вместо лишних `.tg-pill`.
- **`/specs`:** оборачиваем секцию мейнтейнеров в `<details class="tg-ann-box tg-maint-details">` (закрытую по умолчанию, с заголовком `Ответственные за разделы`), убираем `ShortSHA` из карточек списка.
- **`/s/{slug}`:** используем русский статус (через `specStatusLabel` в `specs_page.go`), убираем дублирующий футер SHA-256 (SHA остается в «Паспорте спецификации»).
- **`/architecture`:** в `architecture_page.go` вычисляем обратные зависимости `UsedBy []archRepoDepView` (какие сервисы зависят от данного репозитория); в `architecture.html` убираем `ActorName` из шапки и `Manifest SHA-256` из карточек, делаем `ContractSlug` ссылкой `<a href="/s/{{.ContractSlug}}">`, прячем блок Mermaid под `<details>`, переводим `CONTRACT DRIFT` -> `Контракт устарел`, `synced` -> `Актуален`.
- **`/login`:** упрощаем подзаголовок и добавляем 1-строчную подсказку `Токен можно получить через ctx setup или у администратора команды`.

## Verification Strategy

1. Unit- и HTTP-тесты в `internal/api/simplify_web_ui_test.go` на все сценарии спецификации:
   - Компактная шапка (`4` главных пункта + `<details class="tg-nav-more">` с `Предложения`, `Архитектура`, `События`, `Команда`), отсутствие `overflow: hidden` на `.tg-topnav`, наличие `/architecture` в `ui_enhance.js`.
   - Вырезание fenced и raw YAML frontmatter из `/p/{id}` и `/t/{id}` с сохранением `ContentSHA256` и выводом компактной строки `Волна`.
   - Свернутая секция ответственных на `/specs`, русский статус на `/s/{slug}`, кликабельные ссылки `/s/{slug}` и свернутый Mermaid на `/architecture`, чистые карточки `/inbox` и подсказка на `/login`.
2. Прогон `go test ./internal/api/...`, `./bin/ctx agent arch check`, `go vet ./...`.
3. Визуальная проверка: сборка и запуск/перезагрузка локального `ctx-serve`, снятие реальных скриншотов в headless Chrome (1280px и 1440px) для `/inbox`, `/tasks`, `/specs`, `/architecture`, `/p/{id}`, `/login`.

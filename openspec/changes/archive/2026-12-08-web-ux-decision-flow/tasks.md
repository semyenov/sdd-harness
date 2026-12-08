# Tasks: web-ux-decision-flow

## Phase 1: Server-Side Helpers & View Models

- [x] **1.1 Реализовать серверный парсер секций документа для `/p/{id}`**
  - Создать `internal/api/action_page_sections.go` с функцией `splitActionPageDocumentSections`, учитывающей fenced code blocks (` ``` ` / `~~~`), заголовки `## Документ: ...`, `## Сводка изменений и верификации`, `## Proposal` / `## Design` / `## Tasks` / `## Spec` и разделители `---` перед `## `.
  - Рендерить вводную часть и каждую секцию через `renderEditorialMarkdownWithSeen` с общим `seenIDs` (экранирование raw HTML и уникальные якоря TOC), активировать вкладки только при >= 2 секциях, не изменять `page.BodyMarkdown` и `page.ContentSHA256`.
  - Проверка: `go test -race -run TestSplitActionPageDocumentSections ./internal/api/...`

- [x] **1.2 Реализовать ACL-безопасный резолвер очереди решений `mine`**
  - Создать `internal/api/decision_queue.go` с функцией `resolveDecisionQueue` поверх `buildUnifiedInbox(..., "mine", ...)`, фильтрующей открытые элементы решений (`action_page` с правом ответа и `review`), исключающей текущий элемент и сохраняющей валидный `return_to`.
  - Расширить `actionPageView` и `reviewPageView` в `internal/api/page_templates.go`, подключить резолвер в `internal/api/action_pages.go` и `internal/api/review_page.go`, добавить поддержку `return_to` в `review_page.go` и `inbox_page.go`.
  - Проверка: `go test -race -run TestDecisionQueue ./internal/api/...`

## Phase 2: Templates, Styles & Progressive JS

- [x] **2.1 Добавить Sticky Action Dock, очередь решений и вкладки документов в HTML-шаблоны**
  - Обновить `internal/api/templates/action_page.html`: добавить `.tg-doc-tabs` / `.tg-doc-panel` с кнопкой "Показать все целиком", `.tg-action-dock` (статус, уровень гейта, `data-dock-ann-count`, якорь `#decision-section`, "Пропустить ->" / "Следующий запрос (N) ->"), а также кнопку "Следующий запрос (N) ->" в квитанции ответа и баннере закрытия.
  - Обновить `internal/api/templates/review_page.html`: добавить `.tg-action-dock` (статус, `data-dock-ann-count`, якорь `#sign-section`, "Пропустить ->" / "Следующий запрос (N) ->"), поддержку `ReturnTo` и отображение ссылки "Следующий запрос (N) ->" как на серверной квитанции `ClosedReceipt`, так и динамически в `#sign-receipt` после подтверждения `Ed25519`.
  - Проверка: `go test -race -run TestActionPage ./internal/api/...`

- [x] **2.2 Добавить стили и клиентское поведение без нарушения CSP**
  - Обновить `internal/api/templates/styles.css`: добавить стили `.tg-action-dock`, `.tg-doc-tabs`, `.tg-doc-tab`, `.tg-doc-panel` для светлой/темной темы, узких экранов и `@media print`.
  - Обновить `internal/api/templates/ui_enhance.js`: реализовать `initActionDock()` (живой подсчет заполненных строк `.tg-ann-row` и `IntersectionObserver` для `#decision-section`/`#sign-section`) и `initDocTabs()` (переключение вкладок без перезагрузки, режим "Показать все целиком", авто-переключение при клике по TOC и URL hash, сохранение выбора в `sessionStorage`, переинициализация на `htmx:afterSwap`).
  - Проверка: `go test -race ./internal/api/...`

## Phase 3: Automated Verification

- [x] **3.1 Добавить автоматизированные тесты для всех OpenSpec Scenario**
  - Добавить тесты в `internal/api/decision_flow_test.go` (или `internal/api/action_pages_test.go`), покрывающие каждый `Scenario:` из `openspec/changes/web-ux-decision-flow/specs/action-pages/spec.md`:
    - Sticky Action Dock на `/p/{id}`, `/r/{id}` и `/review/{id}` (статус, счетчик замечаний, быстрый переход, сохранение CSP и `no-store`);
    - Очередь "Следующий запрос (N) ->" на квитанциях ответа/решения и "Пропустить ->" на открытой странице с пробросом `return_to`;
    - Строгая ACL-изоляция очереди `mine` (чужие `restricted`-страницы не раскрываются и не влияют на счетчик `N`, `viewer` не получает очередь);
    - Структурные вкладки документов на `/p/{id}` для чекпоинтов OpenSpec и `## Proposal`/`## Design`/`## Tasks`/`## Spec`, экранирование `<script>`, игнорирование fenced code blocks, режим "Показать все целиком" и отсутствие вкладок на однодокументных страницах.
  - Проверка: `go vet ./... && go test -race ./internal/api/... && ./bin/ctx agent spec validate --dir . --change web-ux-decision-flow`

# Tasks: ui-detail-pages-ergonomics

## Phase 1: Подготовка шаблонных хелперов и структур данных

- [x] **1.1 Добавить `StatusKind` в `reviewReqDiffView` и шаблонные хелперы TOC**
  - Файлы: `internal/api/page_templates.go`, `internal/api/review_page.go`.
  - Добавить поле `StatusKind string` в `reviewReqDiffView` и заполнять его в `buildRequirementDiffViews` (`added`, `removed`, `changed`, `unchanged`, `initial`).
  - Добавить шаблонные хелперы `tocMobile` и `tocDesktop` в `baseTemplateFuncs` для единообразного рендера `<details class="tg-toc-mobile">` (счетчик разделов в `<summary>`, список `.tg-toc-mobile-list`) и `<nav class="tg-aside-card tg-toc-desktop" aria-label="Оглавление">` (список `.tg-toc`).
  - Проверка: `go test ./internal/api -run TestReviewPage`

## Phase 2: Разгрузка шапок, единый мобильный TOC и улучшения детальных шаблонов

- [x] **2.1 Разгрузить `.tg-kicker`, подключить единый TOC и множественные замечания в `action_page.html`**
  - Файл: `internal/api/templates/action_page.html`.
  - Оставить в верхнем `.tg-kicker` только ссылку возврата, статус и бейдж уровня гейта; убрать дублирование `TaskLabel`, `RefLabel`, `AudienceLabel`, `Автор`, `Кому`, `Создано` и дублирующихся ссылок `Тред задачи` / `Согласование /r` (второй `.tg-kicker` показывать только при наличии `ParentPath`).
  - Добавить `Автор` (с `CreatedByBadge`), `Кому` и `Создано` в карточку `.tg-aside` ("Сводка запроса").
  - Подключить `tocMobile` и `tocDesktop`.
  - Перевести блок `.tg-ann-box` (в режимах `confirm` и `single`/`multi`) на `.tg-ann-rows` (`data-ann-rows`, `data-ann-max="50"`), `.tg-ann-row` и кнопки `[data-ann-add]` / `[data-ann-remove]` с сохранением базовой строки для работы без JS.
  - Проверка: `go test ./internal/api -run "TestActionPage|TestEditorial"`

- [x] **2.2 Разгрузить `.tg-kicker`, подключить единый TOC и вынести inline-скрипт композера из `thread.html`**
  - Файл: `internal/api/templates/thread.html`.
  - Оставить в `.tg-kicker` только ссылку возврата, ключ задачи и статус; перенести `Доступ` (`AudienceLabel`) в `.tg-aside`, убрать дублирование метаданных.
  - Подключить `tocMobile` и `tocDesktop`.
  - Удалить inline `<script>` из секции `#reply-box`; добавить на `<form class="tg-composer">` атрибуты `data-thread-composer`, `data-task-id="{{.TaskID}}"` и `data-current-actor="{{.CurrentActorID}}"`.
  - Проверка: `go test ./internal/api -run "TestTaskThread|TestEditorial"`

- [x] **2.3 Разгрузить `.tg-kicker`, добавить копируемый Ed25519-ключ, diff требований и множественные замечания в `review_page.html`**
  - Файл: `internal/api/templates/review_page.html`.
  - Оставить в `.tg-kicker` только ссылку возврата и `StatusBadge` (без дублирования `Ревизия` и `Принимающий`).
  - Заменить плоскую строку `Ранее:` на структурированный diff-блок `.tg-req-diff` (`.tg-req-diff-prev` "Было" и `.tg-req-diff-curr` "Стало") и навесить семантические классы `.tg-req-{{.StatusKind}}` и статус-бейджи.
  - Добавить вывод публичного Ed25519-ключа через `.tg-copyable` (`data-copy-text`) в `#key-reg-box` (безопасными DOM-методами без `innerHTML`) и в `.tg-aside` (`#browser-key-row` / `#browser-key-copy`).
  - Перевести `#ann-box` на `.tg-ann-rows` / `.tg-ann-row` / `[data-ann-add]` / `[data-ann-remove]` и обновить скрипт подписания для сбора всех непустых замечаний в `payload.annotations` (с валидацией обязательного `comment` и подписью `v2`).
  - Проверка: `go test ./internal/api -run "TestReviewPage|TestWorkflowDecision"`

- [x] **2.4 Разгрузить `.tg-kicker` и подключить единый TOC в `spec_detail.html`**
  - Файл: `internal/api/templates/spec_detail.html`.
  - Оставить в `.tg-kicker` только ссылку возврата и статус (без дублирования `rev {{.Revision}}`).
  - Подключить `tocMobile` и `tocDesktop`.
  - Проверка: `go test ./internal/api -run TestEditorialMarkdownHighlightingXSSAndTOC`

## Phase 3: Интерактивность в `ui_enhance.js` и стили в `styles.css`

- [x] **3.1 Реализовать scrollspy, композер треда с черновиками и управление строками замечаний в `ui_enhance.js`**
  - Файл: `internal/api/templates/ui_enhance.js`.
  - Реализовать `initTocScrollspy()` с `IntersectionObserver` (и `scroll`-фоллбэком), очисткой предыдущего observer, подсветкой `.is-active` + `aria-current="location"`, авто-сворачиванием `.tg-toc-mobile` при переходе по якорю и переинициализацией на `htmx:afterSwap`.
  - Перенести логику композера `/t/{id}` (обновление `#reply-delivery-hint`, цитирование `.tg-quote-btn[data-parent]`, очистка `#reply-parent-clear`) и добавить сохранение/восстановление/очистку черновика в `sessionStorage` (`sdd_thread_draft_v1:<task_id>`, без токенов и `_csrf`) с поддержкой `htmx:afterSwap`.
  - Добавить делегированные обработчики `[data-ann-add]` и `[data-ann-remove]` для динамического добавления/удаления `.tg-ann-row` в пределах `data-ann-max` (50).
  - Проверка: `go test ./internal/api -run TestEditorial`

- [x] **3.2 Добавить стили для мобильного TOC, scrollspy, diff требований и множественных замечаний в `styles.css`**
  - Файл: `internal/api/templates/styles.css`.
  - Добавить стили `.tg-toc-mobile`, `.tg-toc-mobile-summary`, `.tg-toc-mobile-list`, `.tg-toc a.is-active`, `.tg-toc-mobile-list a.is-active` и переключение `.tg-toc-desktop` / `.tg-toc-mobile` в `@media (max-width: 1039px)`.
  - Добавить стили `.tg-req-diff`, `.tg-req-diff-prev`, `.tg-req-diff-curr`, `.tg-req-diff-label`, `.tg-req-added`, `.tg-req-removed`, `.tg-req-changed` на базе существующих CSS-переменных светлой и темной тем.
  - Добавить стили `.tg-ann-rows`, `.tg-ann-row`, `.tg-ann-row-actions`, `.tg-ann-add` без внешних URL и `data:image/`.
  - Проверка: `go test ./internal/api -run TestEditorialUINavCountersACLAndCSP`

## Phase 4: Автоматизированные тесты и верификация

- [x] **4.1 Добавить автоматизированные тесты всех сценариев OpenSpec в `editorial_ui_test.go`**
  - Файл: `internal/api/editorial_ui_test.go`.
  - Добавить тесты:
    - `TestEditorialDetailPagesKickerAndAsideDedup`
    - `TestEditorialMobileTOCAndScrollspy`
    - `TestEditorialReviewPageKeyCopyAndRequirementDiff`
    - `TestEditorialThreadComposerDraftAndNoInlineScript`
    - `TestEditorialMultipleReviewAnnotations`
  - Проверка: `go test -race -v ./internal/api -run "TestEditorialDetailPages|TestEditorialMobileTOC|TestEditorialReviewPageKeyCopy|TestEditorialThreadComposer|TestEditorialMultipleReview"`

- [x] **4.2 Выполнить полную верификацию стека и спецификации**
  - Выполнить `go vet ./...`, `go test -race ./...` и `ctx agent spec validate --dir . --change ui-detail-pages-ergonomics`.
  - Убедиться, что все существующие и новые тесты проходят без ошибок и гонок.

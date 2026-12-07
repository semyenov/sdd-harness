# Tasks: api-page-modules-split

## Phase 1: Implementation

- [x] **1.1 Разделить `internal/api/inbox_page.go` на модули по страницам**
  - Оставить в `internal/api/inbox_page.go` только `registerInboxAndThreadHTMLRoutes`, `audienceLabel`, `handleGetInboxHTML`, `buildInboxSelectionLabel`, `buildInboxURL`, `buildInboxEmptyState` и минимально необходимые импорты.
  - Вынести в `internal/api/thread_page.go` обработчики `handleGetTaskThreadHTML`, `handlePostTaskThreadReplyHTML`, хелперы `taskStatusLabel`, `messageKindLabel`, `displayActorName`, `buildTaskThreadView`, `orderedThreadMsg`, `orderThreadMessagesTree`, `buildQuoteSnippet`, `formatRefVersionLabel`.
  - Вынести в `internal/api/tasks_page.go` обработчик `handleGetTasksHTML`.
  - Вынести в `internal/api/specs_page.go` обработчики `handleGetSpecsHTML`, `handleUpsertMaintainerHTML`, `handleDeleteMaintainerHTML`, `handleGetSpecHTML` и хелперы `stripDuplicateLeadingH1`, `isSetextH1Underline`, `nonEmptyPrefix`.
  - Не затрагивать `internal/api/page_templates.go`, `internal/api/server.go`, `internal/api/templates/*` и `internal/store/*`.
  - Проверка: `go vet ./internal/api/...`.

- [x] **1.2 Исправить `TestInboxTriageSpecDetailButtonMobileOrderAndH4Anchors` в `internal/api/inbox_triage_test.go`**
  - Обновить проверку свернутого мобильного оглавления на `<details class="tg-toc-mobile">` (и запрет `<details class="tg-toc-mobile" open>`).
  - Заменить устаревший поиск CSS-селекторов `.tg-spec-head` / `.tg-spec-body-wrap` внутри HTML на проверку HTML-атрибутов (`data-spec-layout="true"`, `class="tg-spec-head"`, `class="tg-spec-body-wrap"`, `<link rel="stylesheet" href="` + `uiAssets.styles.path` + `">`) и проверку внешнего CSS по `GET uiAssets.styles.path` (статус `200 OK`, правила `@media (max-width: 1039px)` для `.tg-split[data-spec-layout] > .tg-main-col`, `.tg-spec-head`, `.tg-toc-mobile`, `.tg-split[data-spec-layout] > .tg-aside`, `.tg-spec-body-wrap` с порядком `order: 1..4`).
  - Сохранить без ослабления все проверки кнопки `"Открыть согласование"`, экранирования `<script>`, якоря `h4` и фильтрации `.tg-toc` (только `h2`/`h3`).
  - Проверка: `go test -race -v -run TestInboxTriageSpecDetailButtonMobileOrderAndH4Anchors ./internal/api`.

- [x] **1.3 Выполнить полную верификацию пакета и спецификации**
  - Запустить `go vet ./...`, `go test -race ./internal/api/...`, `go test -race ./...` (`ctx agent check`) и `ctx agent spec validate --dir . --change api-page-modules-split`.
  - Убедиться, что `git diff --stat` затрагивает только `owned_paths` и файлы `openspec/changes/api-page-modules-split/`.

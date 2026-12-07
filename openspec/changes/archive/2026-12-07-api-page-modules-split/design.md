# Design: api-page-modules-split

## Architecture

Изменение представляет собой структурную декомпозицию одного файла `internal/api/inbox_page.go` (1692 строки) внутри того же Go-пакета `api` без изменения сигнатур, границ сервисов, персистентности, маршрутов или шаблонов, в сочетании с приведением спецификации и теста `TestInboxTriageSpecDetailButtonMobileOrderAndH4Anchors` в соответствие с фактической архитектурой внешнего CSS (`/assets/styles.<hash>.css`) и унифицированного мобильного TOC (`<details class="tg-toc-mobile">`).

### Границы и совместимость

- Все четыре результирующих файла остаются в `package api`: перекрестные вызовы внутренних хелперов (`audienceLabel`, `taskStatusLabel`, `displayActorName`, `formatRefVersionLabel`, `nonEmptyPrefix`) сохраняются без изменения сигнатур и без добавления экспортируемых символов.
- `registerInboxAndThreadHTMLRoutes(r chi.Router, deps Dependencies)` остается точкой регистрации всех HTML-маршрутов в `internal/api/inbox_page.go`, поэтому `internal/api/server.go` и остальные файлы пакета не требуют изменений.
- Проверка мобильного порядка `/s/{slug}` в `TestInboxTriageSpecDetailButtonMobileOrderAndH4Anchors` разделяется на два слоя в соответствии с архитектурой внешнего CSS:
  1. Проверка HTML-ответа `GET /s/mobile-h4-spec`: наличие `data-spec-layout="true"`, `class="tg-spec-head"`, `class="tg-spec-body-wrap"`, свернутого `<details class="tg-toc-mobile">` (и запрет `<details class="tg-toc-mobile" open>`), `<link rel="stylesheet" href="` + `uiAssets.styles.path` + `">`, кнопки `>Открыть согласование</button>`, заголовков/якорей `h1` и `h4`, экрана `<script>` и оглавления `.tg-toc` только для `h2`/`h3`.
  2. Проверка внешнего CSS-ответа `GET <uiAssets.styles.path>`: статус `200 OK` и наличие в медиаблоке `@media (max-width: 1039px)` правил порядка для мобильного чтения:
     - `.tg-split[data-spec-layout] > .tg-main-col` (`display: contents`)
     - `.tg-spec-head` (`order: 1`)
     - `.tg-toc-mobile` (`order: 2`)
     - `.tg-split[data-spec-layout] > .tg-aside` (`order: 3`)
     - `.tg-spec-body-wrap` (`order: 4`)

### Режимы отказов и откат

- Ошибки переноса функций/импортов между файлами одного пакета мгновенно выявляются компилятором (`go vet ./...`, `go test ./...`).
- Риск потери семантики теста при исправлении `TestInboxTriageSpecDetailButtonMobileOrderAndH4Anchors` предотвращается одновременной проверкой как HTML-структуры страницы, так и реально отдаваемого HTTP-роутером файла `uiAssets.styles.path`.
- Откат тривиален: `git revert` коммита возвращает исходный `internal/api/inbox_page.go` без каких-либо миграций БД или изменений контрактов.

## Code Map

Ниже приведена точная раскладка функций исходного `internal/api/inbox_page.go` (1692 строки) по целевым файлам:

- `internal/api/inbox_page.go` -- точка регистрации маршрутов и страница `/inbox` (исходные строки 1-375):
  - `registerInboxAndThreadHTMLRoutes` (строки 23-55) -- регистрация `/`, `/inbox`, `/tasks`, `/specs`, `/specs/maintainers`, `/specs/maintainers/delete`, `/events`, `/s/{slug}`, `/t/{task_id}`, `/t/{task_id}/reply`;
  - `audienceLabel` (строки 57-62) -- общий хелпер подписи видимости (используется также в `thread_page.go` и `action_pages.go`);
  - `handleGetInboxHTML` (строки 64-289) -- обработчик `GET /inbox`;
  - `buildInboxSelectionLabel` (строки 291-310) -- подпись активной выборки/фильтров `/inbox`;
  - `buildInboxURL` (строки 312-330) -- построитель URL переключения вкладок и сброса фильтров;
  - `buildInboxEmptyState` (строки 332-375) -- контекстные пустые состояния `/inbox`.

- `internal/api/thread_page.go` -- страница треда задачи `/t/{task_id}`, отправка ответов и дерево сообщений (исходные строки 377-1087):
  - `handleGetTaskThreadHTML` (строки 377-405) -- обработчик `GET /t/{task_id}`;
  - `handlePostTaskThreadReplyHTML` (строки 407-589) -- обработчик `POST /t/{task_id}/reply` (cookie + CSRF + fail-closed скан + SSE);
  - `taskStatusLabel` (строки 591-607) -- русская подпись статуса задачи (используется также в `tasks_page.go`);
  - `messageKindLabel` (строки 609-628) -- русская подпись типа сообщения;
  - `displayActorName` (строки 630-639) -- отображаемое имя актора (используется также в `specs_page.go`);
  - `buildTaskThreadView` (строки 641-1005) -- сборка полной view-модели треда с ACL, документами `ActionPage`, сообщениями, handoffs и контекстом;
  - `orderedThreadMsg` (строки 1007-1010) -- узел упорядоченного дерева сообщений;
  - `orderThreadMessagesTree` (строки 1012-1053) -- построение дерева ответов по `parent_id` с ограничением глубины;
  - `buildQuoteSnippet` (строки 1055-1072) -- генерация Markdown-цитаты из сообщения;
  - `formatRefVersionLabel` (строки 1074-1087) -- форматирование привязки `requirement_ref/version_ref` (используется также в `inbox_page.go` и `action_pages.go`).

- `internal/api/tasks_page.go` -- обзор всех командных задач `/tasks` (исходные строки 1089-1229):
  - `handleGetTasksHTML` (строки 1089-1229) -- обработчик `GET /tasks` с аутентификацией до БД, пакетной загрузкой workflows и сводкой активных агентов.

- `internal/api/specs_page.go` -- реестр спецификаций, чтение `/s/{slug}` и управление мейнтейнерами (исходные строки 1231-1692):
  - `handleGetSpecsHTML` (строки 1231-1361) -- обработчик `GET /specs`;
  - `handleUpsertMaintainerHTML` (строки 1363-1430) -- обработчик `POST /specs/maintainers`;
  - `handleDeleteMaintainerHTML` (строки 1432-1476) -- обработчик `POST /specs/maintainers/delete`;
  - `handleGetSpecHTML` (строки 1478-1597) -- обработчик `GET /s/{slug}`;
  - `stripDuplicateLeadingH1` (строки 1599-1667) -- удаление дублирующего начального H1 при рендеринге;
  - `isSetextH1Underline` (строки 1669-1684) -- распознавание setext-подчеркивания H1 (`===`);
  - `nonEmptyPrefix` (строки 1686-1692) -- хелпер добавления префикса к непустой строке (используется также в `thread_page.go`).

- `internal/api/inbox_triage_test.go` -- исправление `TestInboxTriageSpecDetailButtonMobileOrderAndH4Anchors` (строки 594-673):
  - обновление проверок мобильного TOC (`<details class="tg-toc-mobile">` и запрет `<details class="tg-toc-mobile" open>`);
  - проверка HTML-разметки (`data-spec-layout="true"`, `class="tg-spec-head"`, `class="tg-spec-body-wrap"`, ссылка `<link rel="stylesheet" href="` + `uiAssets.styles.path` + `">`) и HTTP-загрузка внешнего стиля `uiAssets.styles.path` с проверкой правил `@media (max-width: 1039px)` для мобильного порядка (`order: 1`, `order: 2`, `order: 3`, `order: 4`).

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->
- 2026-12-07: Зафиксировано расхождение между `openspec/specs/action-pages/spec.md` (старый сценарий `<details class="tg-spec-mobile-toc">` и инлайн-CSS) и утвержденной архитектурой единого `<details class="tg-toc-mobile">` + внешнего `/assets/styles.<hash>.css`. Внесена дельта `MODIFIED Requirements` в `specs/action-pages/spec.md` до изменения теста. KEEP: не ослаблять проверку мобильного порядка `@media (max-width: 1039px)` и не трогать `page_templates.go`, `server.go`, `internal/store/`.

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

## Review Pass 1
- Triage counts: `intent_gap=0`, `bad_spec=0`, `patch=1`, `defer=2`, `reject=0`.
- `patch`: В `TestInboxTriageSpecDetailButtonMobileOrderAndH4Anchors` усилена проверка внешнего CSS -- вместо независимого поиска `order: 1..4` по всему медиаблоку проверяется принадлежность каждого свойства (`display: contents;`, `order: 1;`, `order: 2;`, `order: 3;`, `order: 4;`) конкретному `{ ... }` правилу своего селектора внутри `@media (max-width: 1039px)`.
- `defer` (вне области утвержденной спецификации, предсуществовали на `HEAD` `028de9eaef39`):
  1. `TestInboxTriageThreadReplyQuoteCancelAndJumpAnchor` (`internal/api/inbox_triage_test.go:589`): ищет `recipientAutoSwitched` в HTML `/t/{id}`, тогда как JS композера вынесен во внешний `ui_enhance.js`.
  2. `TestInboxSQLACLBeforeLimitSearchQAndSpecH1Dedup` (`internal/api/unified_decisions_test.go:302`): считает вхождения заголовка по всему HTML `/s/same-h1`, где ранее добавленный блок `Краткий обзор (L0/L1)` дублирует название вне `.tg-spec-body-wrap .tg-body` (внутри `.tg-spec-body-wrap .tg-body` дубль H1 корректно удален).
- Наблюдение по синхронизации веток: `main` продвинулся (`028de9eaef39 -> fd7a10a30af5`, коммит `bbb5195`), изменив `internal/api/inbox_page.go` (+233 строки); перед слиянием потребуется синхронизация изменений из `main` в разделенные модули.
- Границы соблюдены: изменены только `owned_paths` (`inbox_page.go`, `thread_page.go`, `tasks_page.go`, `specs_page.go`, `inbox_triage_test.go`) и `openspec/changes/api-page-modules-split/`.

## Verification Strategy

- Валидация OpenSpec: `ctx agent spec validate --dir . --change api-page-modules-split` (должен завершиться `openspec validation OK`).
- Целевой тест на исправление `/s/{slug}`: `go test -race -v -run TestInboxTriageSpecDetailButtonMobileOrderAndH4Anchors ./internal/api`.
- Регрессионный прогон всех тестов HTML-страниц и пакета `internal/api`: `go test -race ./internal/api/...` (включая `inbox_triage_test.go`, `editorial_ui_test.go`, `unified_decisions_test.go`, `action_pages_test.go`, `inbox_test.go`).
- Полная проверка репозитория перед сдачей: `go vet ./...` и `go test -race ./...`.

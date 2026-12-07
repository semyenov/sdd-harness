# Design: inbox-triage-and-response

## Architecture

Изменение затрагивает Go SSR-представление `internal/api` (обработчики, view-модели, встроенные шаблоны `internal/api/templates/*`, рендерер Markdown) и добавляет один read-only метод обратного курсора событий `ListEventsBefore` в `internal/store` (`MemoryStore`, `PGStore`, `sqlc` без миграций БД, так как `events.seq` уже является `BIGSERIAL PRIMARY KEY`). Публичные JSON API `/api/v1/*` и схема таблиц PostgreSQL не изменяются.

### 1. `/inbox` -- синхронизация фильтров (`hx-select-oob`) и возврат к выборке через `/p/{id}`

- **Синхронное OOB-обновление при поиске (`inbox.html`, `inbox_page.go`, `page_templates.go`):**
  - В `inboxPageView` добавляется вычисляемая подпись активной выборки `ActiveSelectionLabel` (например: `Для меня`, `Для меня / L3`, `Вся почта / поиск "auth"`), отображаемая в `<span id="inbox-selection-kicker" ...>` внутри `<header class="tg-page-head">`.
  - Стабильные DOM-идентификаторы в `inbox.html`:
    - `#inbox-selection-kicker` -- подпись активной выборки над `<h1>`;
    - `#inbox-scope-tabs` -- `<nav class="tg-tabs">` со ссылками `MineURL`, `WaitingURL`, `AllURL` (уже содержат текущий `q`, `gate`, `task_id`);
    - `#inbox-gate-chips` -- `<nav class="tg-subfilter">` со ссылками `GateAllURL`, `GateL3URL`, `GateL2URL`, `GateL1URL`, `GateL0URL`;
    - `#inbox-clear-search` -- постоянный `<span>` внутри `.tg-search-bar`, который присутствует в DOM всегда (пустой, когда `.HasQuery == false`, и содержащий `<a class="tg-chip" href="{{.ClearSearchURL}}" ...>Очистить поиск</a>`, когда `.HasQuery == true`);
    - `#inbox-task-filter` -- постоянный контейнер фильтра задачи (пустой, если `.FilterTaskID == ""`, иначе содержит бейдж задачи и ссылку `ClearTaskURL` с актуальным `q`).
  - На поисковой `<form class="tg-search-bar" method="GET" action="/inbox">` и на `<input type="search" name="q">` задается:
    `hx-target="#inbox-list-wrap" hx-select="#inbox-list-wrap" hx-select-oob="#inbox-scope-tabs,#inbox-gate-chips,#inbox-clear-search,#inbox-selection-kicker,#inbox-task-filter" hx-swap="outerHTML" hx-push-url="true"`.
  - Сам `<input type="search" name="q">` не попадает ни в основной `hx-target`, ни в `hx-select-oob`, поэтому остается в DOM с сохранением фокуса и позиции курсора.
  - На ссылках вкладок/чипов/очистки, обновляющих `#inbox-region`, добавляется `hx-select-oob="#inbox-selection-kicker"`, чтобы заголовочная подпись выборки всегда совпадала с активными фильтрами.
  - Без JavaScript `<form method="GET" action="/inbox">` и обычные `<a href="...">` работают на том же SSR-шаблоне.

- **Сохранение выборки через `/p/{id}` (`inbox_page.go`, `action_pages.go`, `action_page.html`):**
  - `safeInboxReturnPath(raw string)` дополнительно проверяет через `url.Parse`, что `u.Scheme == ""`, `u.Host == ""` и `u.Path == "/inbox"` (исключая open redirect, `//`, `\`, `\r\n`).
  - В `handleGetInboxHTML` для элементов `ItemType == "action_page"` (и прямых ссылок ожидающих агентов в полосе `/inbox`) к пути `/p/{id}` добавляется `?return_to=<url.QueryEscape(currentURL)>` (где `currentURL` уже содержит `scope`, `gate`, `task_id`, `q`). JSON API `/api/v1/inbox` (`buildUnifiedInbox`) при этом не меняется.
  - В `handleGetActionPageHTML` читается `returnTo := safeInboxReturnPath(req.URL.Query().Get("return_to"))`:
    - `view.ReturnTo = returnTo`;
    - если `returnTo != ""`, `view.InboxPath = returnTo` (ссылка назад в шапке ведет к исходной выборке), иначе `"/inbox"`.
  - В форме `/p/{id}` (`action_page.html`) передается скрытое поле `<input type="hidden" name="inbox_return_to" value="{{.ReturnTo}}">` (отдельное от `return_to`, чтобы сохранить немедленный `303` редирект в `/inbox` для L1 1-клик формы из `inbox.html` и существующего `tiered_gates_test.go`).
  - В `handleRespondActionPage`:
    - Если передан валидный `return_to` (L1 quick-respond) -> `303 See Other` на `return_to` (как раньше).
    - Иначе если передан валидный `inbox_return_to` -> `303 See Other` на `/p/{id}?return_to=<url.QueryEscape(inboxReturnTo)>`.
    - Иначе -> `303 See Other` на `/p/{id}`.
  - В квитанции отвеченной (и в баннере закрытой) страницы `/p/{id}` при непустом `.ReturnTo` отображается явная ссылка `<a href="{{.ReturnTo}}">Вернуться к выборке</a>` без добавления каких-либо `<form>` элементов.

### 2. `/p/{id}` -- сохранение черновика при 422, явное состояние 409 SHA и кнопка на `/s/{slug}`

- **Черновик формы и привязка ошибки к полю (`action_pages.go`, `page_templates.go`, `action_page.html`):**
  - Вводится структура `actionPageDraft`:
    - `SelectedIDs map[string]bool` (отмеченные `option_id`),
    - `ConfirmL3 bool`,
    - `Comment string`,
    - `AnnotationFilePath`, `AnnotationLineRange`, `AnnotationRequirementRef`, `AnnotationComment string` (первая введенная строка формы замечаний; `AnnotationsOpen bool`, если заполнено хоть одно поле или ошибка в `annotations`),
    - `ReturnTo string` (`inbox_return_to`),
    - `ErrorField string` (`"options"`, `"confirm_l3"`, `"comment"`, `"annotations"`, `"stale_sha"`, `""`).
  - `writeRespondError` принимает опциональный `*actionPageDraft` и передает его в `buildActionPageView`.
  - **Инвариант безопасности (fail-closed):** если `comment` отклонен сканером секретов/PII (`!scanTextClean`), `draft.Comment` очищается перед рендером HTML, чтобы сырой секрет/PII не отражался в теле ответа; аналогично при срабатывании сканера на `annotations` очищаются поля замечаний, при этом остальные безопасные поля (`SelectedIDs`, `ConfirmL3`, чистый `Comment`) сохраняются. При структурных ошибках (пустой `multi`, неснятый `confirm_l3`, невалидный `annotation_file_path` вроде `../escape` или неверный формат `line_range`) все введенные пользователем значения сохраняются в полях формы (экранированы `html/template`).
  - В `action_page.html` сообщение об ошибке рендерится рядом с проблемным полем (`<div id="err-{{.ErrorField}}" class="tg-field-error" role="alert">...</div>`), а проблемному контролу выставляются `aria-invalid="true"`, `aria-describedby="err-..."` и `autofocus` (плюс сохраняется верхний `tg-banner error` для общих ошибок и совместимости; при `ErrorField != ""` верхний баннер кратко указывает на ошибку и якорно ссылается на проблемный блок).
- **Устаревший SHA (`409 Conflict`):**
  - При несовпадении `page.ContentSHA256 != pageSHA` или `page.Status != store.ActionPageStatusOpen` (а также при гонке `store.ErrConflict` из `RecordActionPageResponseTx`) сервер перечитывает актуальную запись `ActionPage` из хранилища и рендерит явный баннер `IsStaleSHA: true` с текущим статусом страницы (`Открыт` с актуальным `ShortSHA` и обновленным hidden `page_sha256`, `Ответ записан` с квитанцией без `<form>`, либо `Закрыт` с причиной без `<form>`).
- **Честная кнопка в паспорте `/s/{slug}` (`spec_detail.html`):**
  - Текст кнопки отправки формы `POST /s/{slug}/open-decision` меняется с `Утвердить спецификацию (/p)` на `Открыть согласование`.

### 3. `/inbox` и `/tasks` -- компактная полоса активных агентов и чистка шума

- **Сводка в 1 строку + `<details>` (`agent_leases.go`, `page_templates.go`, `inbox_page.go`, `inbox.html`, `tasks.html`, `styles.css`):**
  - Вводится структура `activeAgentsSummaryView` (строится общим хелпером `summarizeActiveAgents(agents, returnToPath)`):
    - `TotalCount int`, `SummaryText string` (корректная русская форма: `1 агент в работе`, `2 агента в работе`, `5 агентов в работе`),
    - `WaitingCount int`, `WaitingLinks []activeAgentQuickLink` (прямые ACL-проверенные ссылки на ожидающие `/p/{id}` с безопасным `return_to` на `/inbox`),
    - `ConflictCount int`, `ConflictSummaries []string`.
  - В `inbox.html` и `tasks.html` блок `<section class="tg-agents-strip" aria-label="Активные агенты">` отображает в 1 компактную строку:
    - заголовок/метку `Активные агенты`, сводку (`N агента в работе`, при наличии `M ждет ответа`), прямые ссылки на ожидающие `/p/{id}` и бейдж конфликта (если есть `ConflictSummary`);
    - нативный свернутый `<details class="tg-agents-details">` с `<summary>Подробнее</summary>`, внутри которого находится существующий `<ul class="tg-agents-list">` со всеми строками worktree, `phase=...`, `heartbeat`, `Агент · <kind>`, ссылкой на тред и CSRF-формой `POST /leases/release` ("Освободить").
  - Таким образом, DOM и без JS содержит все данные и проверки `agent_leases_test.go` (`Активные агенты`, `Агент · agy`, `Developer 1`, `/p/<id>`, `Освободить`), а визуально полоса занимает 1 строку над очередью.
- **Чистка технических суффиксов:**
  - Убрать избыточные суффиксы `(/p)`, `(/t)`, `(/r)`, `/r` в видимых текстах ссылок и подзаголовков в `inbox.html`, `tasks.html`, `proposals.html`, `action_page.html`, `thread.html`, `events_page.go` (сохраняя все реальные `href="/p/..."`, `href="/t/..."`, `href="/r/..."` и все текстовые маркеры тестов).

### 4. `/t/{id}` -- разделение "Ответить" / "Цитировать", отмена и якорь к переписке

- **Граница неконфликтности с Волной 1 (`team-directory-and-maintainers`):**
  - Правки в `thread.html` ограничены исключительно: (a) ссылкой `"К переписке (N)"` в шапке/метаданных треда, (b) кнопками действий на карточке сообщения `.tg-msg-actions`, (c) баннером `#reply-parent-banner` и встроенным JS-блоком для кнопок `[data-reply-action]` и `#reply-parent-clear`.
  - Разметка селекторов адресата (`#reply-recipient` и соседние поля формы) не перестраивается; JS-обработчик обращается к `#reply-recipient` защитно (`if (recipientEl)`), чтобы без конфликтов сосуществовать с режимом "По capability" из Волны 1.
- **Механика "Ответить" / "Цитировать" / "Отменить":**
  - В `threadMessageView` (`page_templates.go`, `inbox_page.go`) добавляется `ReplyExcerpt` (`truncateSnippet(stripMarkdownSnippetNoise(m.BodyMarkdown), 120)`).
  - На каждой несистемной карточке сообщения:
    - Основная кнопка: `<button type="button" class="tg-reply-btn" data-reply-action="reply" data-parent="{{.ID}}" data-author="{{.AuthorActorID}}" data-author-name="{{.AuthorName}}" data-excerpt="{{.ReplyExcerpt}}">Ответить</button>`.
    - Вторичная кнопка: `<button type="button" class="tg-quote-btn" data-reply-action="quote" data-parent="{{.ID}}" data-quote="{{.QuoteText}}" data-author="{{.AuthorActorID}}" data-author-name="{{.AuthorName}}" data-excerpt="{{.ReplyExcerpt}}">Цитировать</button>`.
  - При клике на `Ответить`:
    - Устанавливает `#reply-parent-id = parent`.
    - Если привязка была не активна (не в режиме ответа), запоминает `prevRecipient = recipientEl.value` и флаг `recipientAutoSwitched`. При автопереключении `recipientEl` на автора реплики (если автор есть в опциях и не равен `currentActor`) выставляет `recipientAutoSwitched = true`. Если пользователь затем вручную меняет `#reply-recipient` (событие `change`), сбрасывает `recipientAutoSwitched = false`.
    - Показывает `#reply-parent-banner` с `textContent`: `Ответ для <authorName>: "<excerpt>"` (безопасно через `textContent`, без `innerHTML`).
    - Не вставляет цитату в `#reply-body`, фокусирует `#reply-body` и прокручивает к `#reply-box`.
  - При клике на `Цитировать`:
    - Выполняет ту же привязку родителя/баннера/адресата и добавляет `data-quote` в начало `#reply-body` (если этой цитаты еще нет в поле).
  - При клике на `Отменить` (`#reply-parent-clear`):
    - Очищает `#reply-parent-id`, скрывает `#reply-parent-banner`.
    - Если `recipientAutoSwitched === true`, восстанавливает `recipientEl.value = prevRecipient` и вызывает `updateHint()`.
    - Не изменяет и не стирает текст в `#reply-body`.
- **Навигация к переписке:**
  - В шапке треда (рядом с заголовком/кикером и в `.tg-cover-meta`) добавляется якорная ссылка `<a href="#task-messages">К переписке ({{len .Messages}})</a>` (а также в `.tg-aside-actions`).

### 5. `/s/{slug}` -- мобильный порядок чтения и якоря `<h4>`

- **Мобильная раскладка (`spec_detail.html`, `styles.css`):**
  - В `spec_detail.html` контейнер `.tg-split` получает модификатор `.tg-spec-split`:
    - Внутри `<article class="tg-main-col">` выделяются:
      1. `<header class="tg-spec-head">` (кикер со ссылкой назад, статусом и `rev N`, плюс `<h1 class="tg-title">`),
      2. мобильный свернутый `<details class="tg-spec-mobile-toc">` (рендерится при непустом `.TOC`, скрыт на `>= 1040px` через `display: none`; использует `<ul class="tg-toc-mobile">`, чтобы не мешать первому вхождению `class="tg-toc"` в десктопном `<nav>`),
      3. `<div class="tg-spec-body-wrap">` (`.tg-body` + `.tg-footer`).
    - Внутри `<aside class="tg-aside">` находятся паспорт `.tg-spec-passport` (единственная форма `POST /s/{slug}/open-decision`, без дублирования) и десктопное оглавление `<nav class="tg-aside-card tg-spec-desktop-toc" aria-label="Оглавление"><h2 class="tg-aside-title">Оглавление</h2><ul class="tg-toc">...</ul></nav>`.
  - В `@media (max-width: 1039px)`:
    - `.tg-spec-split > .tg-main-col { display: contents; }`
    - `.tg-spec-head { order: 1; }`
    - `.tg-spec-mobile-toc { display: block; order: 2; }`
    - `.tg-spec-split > .tg-aside { position: static; order: 3; max-height: none; }`
    - `.tg-spec-desktop-toc { display: none; }`
    - `.tg-spec-body-wrap { order: 4; min-width: 0; }`
  - На десктопе (`>= 1040px`) сохраняется 2-колоночная сетка `.tg-split` без изменений.
- **Якоря `<h4>` (`markdown_render.go`):**
  - В `renderEditorialMarkdownWithSeen`:
    - обрабатываются заголовки `h.Level == 2 || h.Level == 3 || h.Level == 4` (заголовки `h.Level == 1` по-прежнему не получают `id`);
    - для `h2`, `h3` и `h4` вычисляется уникальный детерминированный `id := uniqueHeadingID(label, seenIDs)` и записывается `h.SetAttributeString("id", []byte(id))`;
    - в возвращаемый срез `toc` (и, соответственно, в `.tg-toc`) попадают строго `h.Level == 2 || h.Level == 3`.

### 6. `/events` -- прозрачность окна и GET-пагинация "Ранее"

- **Слой хранилища (`internal/store/interface.go`, `memory.go`, `postgres.go`, `queries/events.sql`, `dbgen/events.sql.go`):**
  - Добавляется метод `ListEventsBefore(ctx context.Context, beforeSeq int64, limit int) ([]contracts.Event, error)`:
    - SQL: `SELECT seq, kind, entity_id, COALESCE(spec_id, '')::text AS spec_id, revision, summary, payload_json, created_at FROM events WHERE ($1::bigint <= 0 OR seq < $1) ORDER BY seq DESC LIMIT $2;`
    - `MemoryStore`: обход `m.events` с конца к началу с фильтром `beforeSeq <= 0 || ev.Seq < beforeSeq` до `limit` (с тем же верхним ограничением `limit <= 0 || limit > 500 -> 200`, или до 500 для `eventsScanWindow+1 = 401`).
    - Возвращает события в порядке `seq DESC` (самые свежие первыми).
- **Обработчик и шаблон (`/events` -- `events_page.go`, `events.html`):**
  - Константы `eventsScanWindow = 400`, `eventsPageLimit = 120`.
  - Читается опциональный GET-параметр `before_id` (положительный `int64`; некорректное значение безопасно игнорируется и трактуется как `0`).
  - Запрашивается `rawEvents, err := deps.Repo.ListEventsBefore(ctx, beforeID, eventsScanWindow+1)`.
  - `hasMoreInStore := len(rawEvents) > eventsScanWindow`; при `true` срез усекается до `eventsScanWindow`.
  - Каждое событие из `rawEvents` сначала проходит `canActorSeeEvent(ctx, deps.Repo, res.Actor, ev)` (fail-closed ACL до фильтра категории/поиска и до вывода), затем фильтры `category` и `q`.
  - Если набрано `eventsPageLimit` видимых событий до конца `rawEvents`, `hasOlder = true` и `nextBeforeID` равен `seq` последнего показанного события. Иначе, если `hasMoreInStore` истинно, `hasOlder = true` и `nextBeforeID` равен `seq` последнего просмотренного события в `rawEvents`.
  - В `eventsPageView` добавляются поля прозрачности окна:
    - `BeforeID int64`, `ScannedCount int`, `ShownCount int`, `WindowLimit int` (`400`),
    - `HasOlder bool`, `OlderURL string` (`buildEventsURL(category, query, nextBeforeID)`),
    - `LatestURL string` (`buildEventsURL(category, query, 0)`),
    - `WindowSummary string` (например: `Поиск по недавним событиям: просмотрено 400, показано 25` или при `before_id > 0`: `Окно событий до #520: просмотрено 400, показано 18`).
  - В `events.html`:
    - над списком показывается компактная строка состояния окна (`WindowSummary` + ссылка "К новым событиям" при `BeforeID > 0`);
    - точное пустое состояние: при `HasQuery` и `HasOlder` сообщает, что в просмотренном окне совпадений не найдено и предлагает перейти к более ранним событиям (`OlderURL`) или сбросить поиск (`ClearSearchURL`); при `HasOlder == false` явно указывает, что более ранних событий нет;
    - внизу списка (и в пустом состоянии при `HasOlder`) рендерится обычная GET-ссылка `<a class="tg-btn secondary" href="{{.OlderURL}}">Ранее &rarr;</a>`, сохраняющая `category` и `q`.
    - Поисковая форма на `/events` также синхронизирует `#events-tabs`, `#events-clear-search` через `hx-select-oob`, чтобы кнопка "Сбросить" и ссылки категорий не отставали при живом поиске.

## Code Map

- `internal/store/queries/events.sql` -- добавление SQL-запроса `ListEventsBefore` (`seq < $1 ORDER BY seq DESC LIMIT $2`).
- `internal/store/dbgen/events.sql.go` -- перегенерация `sqlc` для `ListEventsBefore`.
- `internal/store/interface.go` -- добавление `ListEventsBefore` в интерфейс `Repository`.
- `internal/store/memory.go` -- реализация `ListEventsBefore` в `MemoryStore`.
- `internal/store/postgres.go` -- реализация `ListEventsBefore` в `PGStore`.
- `internal/api/page_templates.go` -- расширение view-моделей (`actionPageView`, `actionPageOptionView`, `inboxPageView`, `tasksOverviewPageView`, `threadMessageView`, `activeAgentsSummaryView`).
- `internal/api/agent_leases.go` -- хелпер сводки активных агентов (`summarizeActiveAgents`) с подсчетом ожидающих/конфликтов и ACL-ссылками с `return_to`.
- `internal/api/inbox_page.go` -- вычисление `ActiveSelectionLabel`, передача `return_to` в ссылки `/p/{id}`, заполнение `ActiveAgentsSummary`, `ReplyExcerpt` для `/t/{id}`.
- `internal/api/action_pages.go` -- усиление `safeInboxReturnPath`, `actionPageDraft`, сохранение ввода и `ErrorField` в `writeRespondError` (с очисткой полей, отклоненных сканером секретов/PII), обработка `inbox_return_to` (при сохранении `return_to` для L1 1-клик) и явное состояние устаревшего SHA (`409`).
- `internal/api/markdown_render.go` -- назначение детерминированных `id` заголовкам `h2`/`h3`/`h4` при добавлении в `.tg-toc` только `h2`/`h3` и без `id` на `h1`.
- `internal/api/events_page.go` -- курсор `before_id`, вызов `ListEventsBefore`, подсчет окна (`ScannedCount`/`ShownCount`/`HasOlder`), `OlderURL`/`LatestURL`, сохранение `canActorSeeEvent` и очистка суффиксов ссылок.
- `internal/api/templates/inbox.html` -- `hx-select-oob` для вкладок/чипов/кнопки очистки/подписи выборки/фильтра задачи, компактная 1-строчная полоса активных агентов + `<details>`, чистка суффиксов `(/p)`/`(/t)`/`(/r)`.
- `internal/api/templates/tasks.html` -- компактная 1-строчная полоса активных агентов + `<details>`, чистка суффиксов `(/p)`/`(/t)`/`(/r)`.
- `internal/api/templates/action_page.html` -- отображение сохраненных значений черновика, локальные ошибки рядом с полем (`aria-invalid`, `aria-describedby`, `autofocus`), явное состояние устаревшего SHA, hidden `inbox_return_to` и ссылка "Вернуться к выборке" в квитанции ответа (без `<form>`).
- `internal/api/templates/spec_detail.html` -- переименование кнопки в "Открыть согласование", мобильный свернутый `<details>` "Оглавление" и порядок чтения заголовок -> оглавление -> паспорт -> текст.
- `internal/api/templates/thread.html` -- ссылка "К переписке (N)", раздельные кнопки "Ответить" и "Цитировать", баннер с автором и фрагментом реплики, "Отменить" с восстановлением автопереключенного адресата без стирания текста (без пересечения с блоком адресации Волны 1).
- `internal/api/templates/events.html` -- подпись окна поиска, точное пустое состояние, GET-ссылка "Ранее" (`before_id`), OOB-синхронизация фильтров поиска.
- `internal/api/templates/proposals.html` -- чистка суффиксов `(/p)` в подписях.
- `internal/api/templates/styles.css` -- стили компактной полосы активных агентов, `.tg-field-error`, мобильной сетки `.tg-spec-split` (`@media (max-width: 1039px)`), кнопок `.tg-reply-btn` и строки окна/пагинации `/events`.
- `internal/api/inbox_triage_test.go` (новый) -- автоматизированные тесты на все сценарии `specs/action-pages/spec.md` (включая ACL, open redirect, сохранение черновика, fail-closed секреты, устаревший SHA, H4 якоря, `/events` пагинацию и регрессию хуков).

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

- **2026-12-07 (Pass 1 -- Blind Hunter + Edge Case Hunter vs `47d4d6e7b999`):** `intent_gap=0`, `bad_spec=0`, `patch=4` (`medium=2, low=2`), `defer=0`, `reject=0`. `addressed_findings`:
  1. `internal/store/dbgen/{audit.sql.go,models.go}` (`patch/low`): убран нецелевой diff от `sqlc generate`, оставлен только сгенерированный `ListEventsBefore` в `dbgen/events.sql.go`.
  2. `internal/api/action_pages.go` (`patch/medium`): добавлена централизованная очистка `sanitizeDraftForErrorRender` перед каждым рендером `writeRespondError` (fail-closed защита от отражения несканированных полей замечаний/комментария при ошибке в другом поле) и прокинут `draft` в ветки ошибок `proposal_approve`/`spec_approve`.
  3. `internal/api/agent_leases.go` (`patch/low`): `appendInboxReturnTo` сделан идемпотентным (защита от дублирования `return_to=` в сводке активных агентов на `/inbox`).
  4. `internal/api/templates/thread.html` (`patch/medium`): при переключении `"Ответить"` с чужой реплики на собственную реплику восстанавливается ранее автопереключенный адресат (`else if (recipientAutoSwitched)`).

## Verification Strategy

1. **Новые автоматизированные тесты (`internal/api/inbox_triage_test.go`):**
   - `/inbox` `hx-select-oob`: наличие постоянных контейнеров (`#inbox-scope-tabs`, `#inbox-gate-chips`, `#inbox-clear-search`, `#inbox-selection-kicker`, `#inbox-task-filter`), корректные `href` с `q`/`gate`/`task_id`, отсутствие `<input name="q">` внутри OOB-целей, работа без JS.
   - `return_to` через `/p/{id}`: передача `return_to` из `/inbox`, отклонение небезопасных `return_to` (`//evil.com`, `https://evil.com`, `/tasks`), сохранение L1 1-клик редиректа, появление ссылки "Вернуться к выборке" с исходными `scope`/`gate`/`task_id`/`q` на квитанции `/p/{id}` и отсутствие `<form>` на отвеченной странице.
   - `/p/{id}` черновик и ошибки: при `422` (пустой `multi`, неснятый `confirm_l3`, невалидный `annotation_file_path`) в HTML сохраняются `checked`, `comment` и поля замечаний, отображается ошибка у поля с `aria-invalid="true"` и `autofocus`; при `422` от сканера секретов/PII секрет не отражается в HTML; при `409` устаревшем SHA выводится явное состояние с актуальным статусом.
   - `/s/{slug}`: кнопка "Открыть согласование" вместо "Утвердить спецификацию (/p)", мобильный `<details>` "Оглавление" без `open`, десктопный `.tg-split`/`.tg-aside`/`.tg-toc`, якоря `id="sec-..."` на `<h4>` (`Scenario:`) без попадания `<h4>` в `.tg-toc` и без `id` на `<h1>`.
   - `/inbox` и `/tasks` активные агенты: 1-строчная сводка с числом агентов/ожидающих, ACL-проверенными ссылками на `/p/{id}` и конфликтами, детали и кнопка "Освободить" внутри `<details>`, скрытие чужой `restricted` ссылки от `dev-2`.
   - `/t/{id}`: ссылка "К переписке (N)", отдельные кнопки "Ответить" (`data-reply-action="reply"`, `data-excerpt`) и "Цитировать" (`data-reply-action="quote"`, `data-quote`), кнопка "Отменить" и логика восстановления автопереключенного адресата без очистки текста.
   - `/events`: подпись окна поиска (`просмотрено`/`показано`), GET-пагинация `before_id` ("Ранее") с сохранением `category` и `q`, проверка `canActorSeeEvent` на второй странице пагинации (чужое `restricted` событие не утекает), точное пустое состояние и `ListEventsBefore` unit/store тест (включая `PGStore` при наличии PostgreSQL).
2. **Полная регрессия репозитория:**
   - `ctx agent check --dir <wt>` (`go vet ./...`, `go test ./...`) и `go test -race ./...` (включая `action_pages_test.go`, `editorial_ui_test.go`, `agent_leases_test.go`, `tiered_gates_test.go`, `task_mail_test.go`, `task_thread_context_test.go`, `unified_decisions_test.go`).
   - `ctx agent spec validate --dir <wt> --change inbox-triage-and-response`.
   - Проверка инвариантов стека (`cmd/harness-hook` только stdlib, строгий `actionPageCSP`, `Cache-Control: no-store`, отсутствие внешних URL).

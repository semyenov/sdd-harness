# Design: web-ux-decision-flow

## Architecture

Решение строится полностью в слое Go SSR (`internal/api`) и встроенных статических ресурсов (`internal/api/templates`) без добавления новых API-эндпоинтов, миграций БД или фронтенд-сборщиков.

### 1. Sticky Action Dock на `/p/{id}`, `/r/{id}` и `/review/{id}`

- В шаблонах `action_page.html` и `review_page.html` внутри `.tg-main-col` (в нижней части колонки чтения) рендерится компактная панель `<div class="tg-action-dock" data-action-dock ...>`.
- Позиционирование: `position: sticky; bottom: 12px; z-index: 25` (ниже `.tg-topbar-wrap` `z-index: 40`, `<dialog>` и SSE-тоста), с фоном `var(--header-bg)`, `backdrop-filter: blur(12px)`, рамкой `var(--border-strong)` и тенью `var(--shadow-md)`. При `@media print` панель скрывается (`display: none`).
- Содержимое панели:
  - Индикатор статуса (`.tg-status-inline`) и опциональный бейдж уровня гейта (`L1` / `L2` / `L3` на `/p/{id}`).
  - Счетчик замечаний/аннотаций (`data-dock-ann-count`):
    - На открытой странице с редактируемой формой замечаний (`AllowComment && CanRespond` на `/p/{id}`, `CanSign` на `/r/{id}`/`/review/{id}`) инициализируется количеством непустых строк `.tg-ann-row` и обновляется в `ui_enhance.js` при вводе текста (`input`), добавлении (`[data-ann-add]`) и удалении (`[data-ann-remove]`) строк, а также при `htmx:afterSwap`.
    - На квитанции ответа/решения показывает число записанных замечаний (`len(.ResponseAnnotations)` или `len(.RecordedAnnotations)`), если оно больше нуля.
  - Кнопки быстрых действий:
    - На открытой странице: якорная кнопка перехода к форме (`href="#decision-section"` "К выбору" на `/p/{id}`, `href="#sign-section"` "К подписи" на `/r/{id}`/`/review/{id}`), плюс вторичная ссылка "Пропустить ->", если в очереди `mine` есть следующий открытый элемент.
    - На закрытой/отвеченной странице (квитанции): ссылка "Следующий запрос (N) ->", если `N > 0`, либо ссылка возврата к выборке/во входящие.
- В `ui_enhance.js` функция `initActionDock()` дополнительно отслеживает видимость `#decision-section` / `#sign-section` через `IntersectionObserver` (если поддерживается браузером) и добавляет класс `is-target-visible` на кнопку якоря, чтобы мягко приглушать ее, когда форма уже на экране, не ломая работу без JS.

### 2. Очередь решений ("Следующий запрос (N) ->" и "Пропустить")

- Выделяется единый серверный helper `resolveDecisionQueue(ctx, repo, actor, currentItemType, currentID, returnTo)` (в `internal/api/action_pages.go` или новом файле `internal/api/decision_queue.go`).
- Источник данных: вызов существующего ACL-безопасного `buildUnifiedInbox(ctx, repo, actor, "mine", "", "", "", 100)`.
- Правила фильтрации очереди решений:
  - Берутся только открытые элементы, требующие действия пользователя:
    - `ItemType == "action_page"` со статусом `open` (где пользователь вправе отвечать: не `viewer`, для `proposal_approve`/`spec_approve` -- `admin`, для адресной страницы -- адресат или `admin`);
    - `ItemType == "review"` (ожидающее согласование `workflow.Pending`, уже отфильтрованное для текущего `actor` в `buildUnifiedInbox`).
  - Текущий элемент (`item.ItemType == currentItemType && item.ID == currentID`) исключается из списка.
  - Порядок элементов сохраняется детерминированным (сортировка `buildUnifiedInbox`).
  - Если после фильтрации осталось `N > 0` элементов:
    - `NextQueueRemaining = N`;
    - `NextQueueURL` = `items[0].URLPath` с безопасным пробросом `return_to` через `appendInboxReturnTo`, если `returnTo` валиден;
    - `NextQueueTitle` = `items[0].Title`.
  - Если `N == 0`: `NextQueueRemaining = 0`, `NextQueueURL = ""`.
- Гарантии ACL:
  - Все `restricted`-страницы и чужие согласования отсеиваются внутри `buildUnifiedInbox` и `ListActionPages(..., EnforceACL: true)` до подсчета `N` и выбора `items[0]`.
  - Для неавторизованных пользователей и роли `viewer` очередь не вычисляется (возвращается пустой результат).
- Отображение в UI:
  - `/p/{id}` (`action_page.html`):
    - На квитанции ответа (`answered`) и баннере закрытия (`closed`): основная кнопка `<a class="tg-btn" href="{{.NextQueueURL}}">Следующий запрос ({{.NextQueueRemaining}}) -></a>` при `NextQueueRemaining > 0`, иначе спокойная ссылка возврата в выборку/входящие.
    - На открытой странице (`open`): кнопка "Пропустить ->" в `.tg-action-dock` и `.tg-aside-actions` при `NextQueueRemaining > 0`.
  - `/r/{id}` и `/review/{id}` (`review_page.html`, `review_page.go`):
    - Поддержка безопасного query-параметра `return_to` (валидация через `safeInboxReturnPath`) аналогично `/p/{id}` и проброс `return_to` из `inbox_page.go` для элементов `review`.
    - На серверной квитанции (`ClosedReceipt`) и в `.tg-action-dock`: аналогичные кнопки "Следующий запрос (N) ->" и "Пропустить ->".
    - После клиентского подтверждения `Ed25519` (в inline-скрипте `review_page.html` при показе `#sign-receipt`): скрипт использует предварительно отрендеренные `data-next-queue-url` и `data-next-queue-remaining` (только безопасные same-origin пути, сгенерированные сервером) для добавления ссылки "Следующий запрос (N) ->" прямо в квитанцию `#sign-receipt` и обновления `.tg-action-dock` без перезагрузки.

### 3. Структурные вкладки/секции документа на `/p/{id}`

- Серверный парсер `splitActionPageDocumentSections(bodyMarkdown string)` (в `internal/api/action_page_sections.go`) анализирует исходный `BodyMarkdown` без изменения `page.BodyMarkdown` и `page.ContentSHA256`:
  - Учитывает открытые/закрытые fenced code blocks (```` ``` ```` и `~~~`), чтобы заголовки и `---` внутри примеров кода никогда не разбивали документ.
  - Распознает границы документов/секций уровня `## `:
    1. Стандартные заголовки чекпоинтов OpenSpec из `ctxclient.PublishCheckpoint`: `## Сводка изменений и верификации` и `## Документ: <relPath>`.
    2. Именованные разделы OpenSpec: `## Proposal`, `## Design`, `## Tasks`, `## Spec`, `## Specs` (без учета регистра).
    3. Любые `## <Заголовок>`, которым непосредственно предшествует разделитель документа `---` (через пустые строки).
  - Условие активации вкладок: найдено **не менее 2** структурных секций. Если секций меньше 2, парсер возвращает пустой срез, и `/p/{id}` рендерится классическим сплошным блоком `.tg-body` без панели вкладок.
  - Вводный блок до первой секции (например `# CHECKPOINT 1 (План): <slug>` и список включенных файлов) сохраняется в `IntroHTML` и отображается над панелью вкладок, чтобы контекст чекпоинта оставался виден на любой вкладке.
  - Для каждой секции вычисляются:
    - `ID`: уникальный детерминированный идентификатор (`doc-sec-1`, `doc-sec-2`, ... или slug через `uniqueHeadingID`);
    - `Label`: короткая подпись вкладки (`proposal.md` -> `Proposal`, `design.md` -> `Design`, `tasks.md` -> `Tasks`, `specs/<cap>/spec.md` -> `Spec: <cap>`, `Сводка изменений и верификации` -> `Сводка`, иначе текст заголовка `## `);
    - `BodyHTML`: результат `renderEditorialMarkdownWithSeen(sectionMarkdown, seenIDs)` с общим `seenIDs`, гарантирующим экранирование сырого HTML и уникальность всех `id` заголовков во всем документе;
    - объединенный `TOC` страницы собирается из заголовков `IntroHTML` и всех секций в исходном порядке.
- Рендер в `action_page.html` и поведение в `ui_enhance.js`:
  - Панель вкладок `<div class="tg-doc-tabs" role="tablist" data-doc-tabs data-page-id="{{.ID}}">` содержит кнопки для каждой секции (`role="tab"`, `data-doc-tab="{{.ID}}"`) и кнопку режима "Показать все целиком" (`data-doc-tab="all"`).
  - Все панели `<section class="tg-doc-panel" data-doc-panel="{{.ID}}" role="tabpanel">...</section>` рендерятся в DOM без атрибута `hidden`, чтобы при отключенном JS и при печати пользователь видел полный документ.
  - При загрузке `ui_enhance.js` (`initDocTabs()`):
    - Если `window.location.hash` указывает на элемент внутри конкретной `.tg-doc-panel`, активируется именно эта вкладка;
    - Иначе восстанавливается последний выбор из `sessionStorage` по ключу `sdd_doc_tab_v1:<page_id>` (включая `"all"`), либо активируется первая секция;
    - Переключение вкладки скрывает неактивные панели (`panel.hidden = true`), выставляет `aria-selected="true"` на активной кнопке, сохраняет выбор в `sessionStorage` и переинициализирует `initTocScrollspy()`;
    - Нажатие "Показать все целиком" снимает `hidden` со всех панелей;
    - Клик по ссылке в `.tg-toc` или `.tg-toc-mobile`, указывающей на заголовок внутри скрытой панели, автоматически переключает активную вкладку на содержащую его панель и прокручивает к целевому заголовку.

## Code Map

- `internal/api/action_page_sections.go` (новый) -- серверный парсер `splitActionPageDocumentSections`, извлечение коротких меток вкладок OpenSpec и рендер секций с общим `seenIDs` через `renderEditorialMarkdownWithSeen`.
- `internal/api/decision_queue.go` (новый) -- ACL-безопасный helper `resolveDecisionQueue` поверх `buildUnifiedInbox(..., "mine", ...)` для вычисления `NextQueueURL`, `NextQueueTitle` и `NextQueueRemaining`.
- `internal/api/page_templates.go` -- расширение `actionPageView` (поля `DocIntroHTML`, `DocSections`, `NextQueueURL`, `NextQueueTitle`, `NextQueueRemaining`, `InitialAnnCount`) и `reviewPageView` (поля `ReturnTo`, `InboxPath`, `NextQueueURL`, `NextQueueTitle`, `NextQueueRemaining`).
- `internal/api/action_pages.go` -- подключение `splitActionPageDocumentSections` и `resolveDecisionQueue` в `buildActionPageView`.
- `internal/api/review_page.go` -- валидация `return_to` через `safeInboxReturnPath` и подключение `resolveDecisionQueue` в `handleGetReviewPageHTML`.
- `internal/api/inbox_page.go` -- проброс `return_to` для ссылок `review` аналогично `action_page`.
- `internal/api/templates/action_page.html` -- разметка панели вкладок `.tg-doc-tabs` / `.tg-doc-panel`, sticky-панели `.tg-action-dock`, кнопок "Следующий запрос (N) ->" и "Пропустить ->".
- `internal/api/templates/review_page.html` -- разметка sticky-панели `.tg-action-dock`, кнопок "Следующий запрос (N) ->" и "Пропустить ->" (включая обновление квитанции `#sign-receipt` после `Ed25519`-подписи) и ссылки возврата `ReturnTo`.
- `internal/api/templates/styles.css` -- стили `.tg-action-dock`, `.tg-doc-tabs`, `.tg-doc-tab`, `.tg-doc-panel` с поддержкой светлой/темной темы, мобильной адаптации и `@media print`.
- `internal/api/templates/ui_enhance.js` -- `initActionDock()` (живой подсчет заполненных строк `.tg-ann-row` и `IntersectionObserver`), `initDocTabs()` (переключение вкладок, режим "Показать все целиком", переключение при клике по TOC/hash, `sessionStorage`, интеграция с `htmx:afterSwap`).
- `internal/api/action_pages_test.go` (или `internal/api/decision_flow_test.go`) -- unit и HTTP SSR тесты для всех сценариев OpenSpec.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->
- Pass 1 (Blind Hunter + Edge Case Hunter): `intent_gap=0, bad_spec=0, patch=4, defer=0, reject=0`
  - Patch 1: добавлено `.tg-dock-ann-pill[hidden] { display: none; }` в `styles.css` и уточнено скрытие `.tg-dock-ann-pill` в `action_page.html` при отсутствии live-редактирования и 0 замечаниях.
  - Patch 2: добавлено декодирование `window.location.hash` через `decodeURIComponent` в `initDocTabs()`, глобальный слушатель `hashchange` и обработка `.tg-cmdk-item[href^="#"]` в `ui_enhance.js`.
  - Patch 3: усилена проверка `case "review":` в `resolveDecisionQueue` (`actor.Role == contracts.RoleAdmin && strings.TrimSpace(it.RecipientActorID) == actor.ID`).
  - Patch 4: добавлены тесты на ровно 1 секцию OpenSpec, фильтрацию невалидных `return_to`, исключение неподписываемого `review` для не-админа и наличие CSS/JS патчей в ассетах.

## Verification Strategy

- Unit-тесты парсера `splitActionPageDocumentSections`: чекпоинт OpenSpec (`## Документ: proposal.md`, `design.md`, `tasks.md`, `specs/...`), классические `## Proposal` / `## Design` / `## Tasks` / `## Spec`, `---` разделители, игнорирование заголовков внутри fenced code blocks, экранирование `<script>` в секциях, отсутствие вкладок при < 2 секциях, неизменность `content_sha256`.
- HTTP SSR тесты очереди `resolveDecisionQueue` на `/p/{id}`, `/r/{id}` и `/review/{id}`: порядок очереди `mine`, точный счетчик `N`, проброс `return_to`, отображение "Следующий запрос (N) ->" на квитанции и "Пропустить ->" на открытой странице, а также строгая проверка ACL (чужая `restricted`-страница не попадает в ссылку и не увеличивает `N`, роль `viewer` не получает очередь).
- HTTP SSR тесты разметки `.tg-action-dock` на `/p/{id}`, `/r/{id}` и `/review/{id}`: статус, счетчик замечаний (`data-dock-ann-count`), якоря `#decision-section` / `#sign-section`, сохранение строгого `Content-Security-Policy` и `Cache-Control: no-store`.
- Проверка `go vet ./...`, `go test -race ./internal/api/...` и `ctx agent spec validate`.

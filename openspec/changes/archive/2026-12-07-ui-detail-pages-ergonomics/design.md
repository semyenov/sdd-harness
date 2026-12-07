# Design: ui-detail-pages-ergonomics

## Architecture

Изменение ограничено слоем Go SSR-представления (`internal/api/` и встроенные шаблоны/ассеты `internal/api/templates/`). База данных, доменные контракты `internal/contracts/`, хранилище `internal/store/` и API-эндпоинты не меняются.

### 1. Разделение ролей `.tg-kicker` и `.tg-aside` на детальных страницах

- `.tg-kicker` над `<h1>` выполняет роль краткой навигационной и статусной строки (не более 2-3 элементов):
  - `/p/{id}` (`action_page.html`): ссылка возврата (`<- Почта`), статус (`.tg-status-inline`), бейдж уровня гейта (`.tg-pill`, если задан). Второй `.tg-kicker` рендерится только при наличии `ParentPath` ("В ответ на: ..."), без дублирования ссылок `Тред задачи` и `Согласование /r`, которые уже есть в `.tg-aside-actions`. В карточку `.tg-aside` ("Сводка запроса") добавляются строки `Автор` (с `CreatedByBadge`), `Кому` (если задан адресат) и `Создано` (`CreatedAt`).
  - `/t/{id}` (`thread.html`): ссылка возврата (`<- Все задачи`), ключ задачи (`TaskLabel`), статус (`TaskStatusLabel`). Строки `Версия` (`LatestVersion`) и `Доступ` (`AudienceLabel`) выводятся в карточке `.tg-aside` ("Сводка задачи"); из `.tg-cover-meta` убирается дублирование с `.tg-aside` либо оставляется только краткий контекст без повторения таблицы ключей.
  - `/r/{id}` (`review_page.html`): ссылка возврата (`<- Почта`) и статус (`StatusBadge`). `Ревизия` и `Принимающий` остаются только в `.tg-aside` ("Согласование").
  - `/s/{slug}` (`spec_detail.html`): ссылка возврата (`<- Все спецификации`) и статус (`Status`). `Ревизия` (`rev N`) остается только в `.tg-aside` ("Паспорт спецификации").

### 2. Единый мобильный сворачиваемый TOC и Scrollspy

- Для всех трех страниц с оглавлением (`/s/{slug}`, `/p/{id}`, `/t/{id}`) при `len(.TOC) > 0`:
  - В `.tg-main-col` (перед телом документа) или в начале разметки рендерится нативный свернутый блок `<details class="tg-toc-mobile"><summary class="tg-toc-mobile-summary">Оглавление ({{len .TOC}})</summary><ul class="tg-toc-mobile-list">...</ul></details>`. Использование отдельного класса `.tg-toc-mobile-list` гарантирует полную совместимость с существующим контрактом `class="tg-toc"` в `.tg-aside` и тестом `TestEditorialMarkdownHighlightingXSSAndTOC`.
  - В `.tg-aside` сохраняется `<nav class="tg-aside-card tg-toc-desktop" aria-label="Оглавление">` с `<ul class="tg-toc">`.
  - CSS медиа-правила:
    - По умолчанию (`>= 1040px`): `.tg-toc-mobile { display: none; }`, `.tg-toc-desktop` виден в sticky `.tg-aside`.
    - При `@media (max-width: 1039px)`: `.tg-toc-desktop { display: none; }`, `.tg-toc-mobile { display: block; }`.
  - В `page_templates.go` добавляются шаблонные функции-помощники `tocMobile` и `tocDesktop` (или единый фрагмент), чтобы разметка оглавления на `/s/{slug}`, `/p/{id}` и `/t/{id}` была строго единообразной.
- **Scrollspy в `ui_enhance.js`**:
  - Функция `initTocScrollspy()` вызывается при загрузке страницы и на `htmx:afterSwap`.
  - Перед новой инициализацией отключает предыдущий `IntersectionObserver` и снимает старый `scroll`-слушатель (исключая утечки после `hx-boost`).
  - Собирает уникальные целевые заголовки по `href="#..."` из `.tg-toc a, .tg-toc-mobile-list a`.
  - Наблюдает заголовки через `IntersectionObserver` (`rootMargin: "-76px 0px -65% 0px"`, фоллбэк на `scroll`-позицию), выставляет класс `.is-active` и `aria-current="location"` соответствующим ссылкам в `.tg-toc` и `.tg-toc-mobile-list`.
  - При клике по ссылке внутри `.tg-toc-mobile` автоматически закрывает `<details class="tg-toc-mobile">` (`details.open = false`).

### 3. `/r/{id}`: копируемый Ed25519-ключ браузера и визуальный diff требований

- **Публичный Ed25519-ключ браузера**:
  - В `.tg-aside` ("Согласование") добавляется скрытая по умолчанию строка `<div class="tg-kv-row" id="browser-key-row" style="display:none"><dt>Ключ браузера</dt><dd><button type="button" id="browser-key-copy" class="tg-copyable" data-copy-text="" title="Нажмите, чтобы скопировать открытый ключ Ed25519"></button></dd></div>` (рендерится при `.CanSign`).
  - В скрипте `review_page.html` после получения `pub` из `crypto.subtle.exportKey("raw", pair.publicKey)`:
    - Заполняется `#browser-key-copy` (`data-copy-text = pub`, видимый текст -- сокращенный ключ вида `<первые 12 символов>...`, строка `#browser-key-row` становится видимой).
    - Если `pub !== expectedPub`: `#key-reg-box` заполняется через безопасные DOM-узлы (`document.createElement`, `textContent` -- без `innerHTML`!): пояснительный текст + кнопка `<button type="button" class="tg-copyable" data-copy-text="<pub>" title="Нажмите, чтобы скопировать открытый ключ Ed25519">`. Копирование срабатывает через существующий делегированный обработчик `[data-copy-text]` в `ui_enhance.js`.
- **Визуальный diff требований**:
  - В `reviewReqDiffView` (`page_templates.go`) добавляется поле `StatusKind string` (`"added"`, `"removed"`, `"changed"`, `"unchanged"`, `"initial"`), заполняемое в `buildRequirementDiffViews` (`review_page.go`).
  - В `review_page.html` элемент `.tg-req-item` получает модификатор `tg-req-{{.StatusKind}}`, статус выводится бейджем `.tg-pill` (с модификаторами `tg-pill-ok` / `tg-pill-danger` / `tg-pill-warn`), а при непустом `.Prev` вместо плоской строки `Ранее:` рендерится структурированный блок:
    ```html
    <div class="tg-req-diff">
      <div class="tg-req-diff-prev"><span class="tg-req-diff-label">Было</span><div>{{.Prev}}</div></div>
      <div class="tg-req-diff-curr"><span class="tg-req-diff-label">Стало</span><div>{{.Text}}</div></div>
    </div>
    ```
  - Стили `.tg-req-diff`, `.tg-req-diff-prev`, `.tg-req-diff-curr`, `.tg-req-added`, `.tg-req-removed`, `.tg-req-changed` используют существующие CSS-переменные обеих тем (`--hl-del-bg`, `--hl-add-bg`, `--danger`, `--ok-dot`, `--warn-border`).

### 4. Композер `/t/{id}` в `ui_enhance.js` и черновики в `sessionStorage`

- Из `thread.html` полностью удаляется inline `<script>`.
- На `<form class="tg-composer" ...>` добавляются атрибуты `data-thread-composer`, `data-task-id="{{.TaskID}}"` и `data-current-actor="{{.CurrentActorID}}"`.
- В `ui_enhance.js` добавляется модуль `initThreadComposer()` (вызывается при старте и на `htmx:afterSwap`) и делегированные обработчики:
  - Обновление `#reply-delivery-hint` при изменении `#reply-recipient` или `#reply-kind`.
  - Обработка кликов по `.tg-quote-btn[data-parent]` и `#reply-parent-clear` (работает после `hx-boost` без повторного навешивания глобальных слушателей).
  - Сохранение черновика в `sessionStorage` под ключом `sdd_thread_draft_v1:<task_id>` в формате JSON `{ body, recipient, kind, parent_id, parent_text }` при `input`/`change` (внутри `try/catch`).
  - Восстановление черновика при инициализации композера (если `#reply-body` пуст и для `task_id` есть сохраненный черновик; восстановление `#reply-parent-banner` при наличии `parent_id`).
  - Очистка ключа черновика при `submit` формы (или когда все поля пусты). Поля `_csrf` и любые токены/cookies никогда не записываются в `sessionStorage`.

### 5. Множественные структурированные замечания на `/p/{id}` и `/r/{id}`

- В `action_page.html` (в обоих режимах `confirm` и `single`/`multi` при `.AllowComment`) и в `review_page.html` (при `.CanSign`) блок `.tg-ann-box` переводится на общую структуру:
  - Контейнер `<div class="tg-ann-rows" data-ann-rows data-ann-max="50">` с одной начальной строкой `<div class="tg-ann-row">` (graceful degradation: без JS отправляется стандартная строка `annotation_*`).
  - В каждой строке `.tg-ann-row`: поля `annotation_file_path`, `annotation_line_range`, `annotation_requirement_ref`, `annotation_comment` (с `data-ann-field="file_path|line_range|requirement_ref|comment"`) и кнопка `<button type="button" class="tg-btn secondary tg-ann-remove" data-ann-remove aria-label="Удалить замечание">Удалить</button>`.
  - Кнопка добавления `<button type="button" class="tg-btn secondary tg-ann-add" data-ann-add>+ Добавить замечание</button>`.
- В `ui_enhance.js`:
  - Делегированный клик `[data-ann-add]`: клонирует первую `.tg-ann-row` в ближайшем `[data-ann-rows]`, очищает значения всех `input`, сбрасывает `id` (если есть), добавляет строку в контейнер (не превышая `data-ann-max`, по умолчанию 50), обновляет видимость кнопок удаления и переводит фокус в первое поле новой строки.
  - Делегированный клик `[data-ann-remove]`: если строк больше 1 -- удаляет текущую `.tg-ann-row`; если строка последняя -- очищает значения ее полей.
- В `review_page.html`:
  - Скрипт подписания при клике `#confirm-btn` перебирает все `.tg-ann-row` внутри `#ann-box`, считывает поля через `[data-ann-field="..."]`, пропускает полностью пустые строки, проверяет что у каждой непустой строки заполнен `comment` (иначе выводит ошибку в `#sign-error` и прерывает отправку), формирует массив `annotations`. Если `annotations.length > 0`, передает `payload.annotations = annotations` и вычисляет `signText = ["sdd-harness/chat-confirmation/v2", taskID, snapshot, sha256Hex(JSON.stringify(payload.annotations))].join("\n")`.

## Code Map

- `internal/api/page_templates.go` -- добавление `StatusKind` в `reviewReqDiffView`, шаблонные хелперы `tocMobile` / `tocDesktop` для единообразного рендера оглавления.
- `internal/api/review_page.go` -- заполнение `StatusKind` в `buildRequirementDiffViews` (`added`, `removed`, `changed`, `unchanged`, `initial`).
- `internal/api/templates/action_page.html` -- разгрузка `.tg-kicker`, перенос `Автор`/`Кому`/`Создано` в `.tg-aside`, добавление `tocMobile` + `.tg-toc-desktop`, разметка множественных замечаний `.tg-ann-rows` / `.tg-ann-row` / `[data-ann-add]` / `[data-ann-remove]`.
- `internal/api/templates/thread.html` -- разгрузка `.tg-kicker` и `.tg-cover-meta`, добавление `Доступ` в `.tg-aside`, добавление `tocMobile` + `.tg-toc-desktop`, удаление inline `<script>` и добавление `data-thread-composer`, `data-task-id`, `data-current-actor` на форму ответа.
- `internal/api/templates/review_page.html` -- разгрузка `.tg-kicker`, структурированный diff требований `.tg-req-diff` (`Было` / `Стало`) и статус-модификаторы `.tg-req-{{.StatusKind}}`, отображение публичного Ed25519-ключа через `.tg-copyable` в `#key-reg-box` и `.tg-aside`, множественные строки замечаний `.tg-ann-row` и сбор массива `payload.annotations` при подписи `v2`.
- `internal/api/templates/spec_detail.html` -- разгрузка `.tg-kicker`, добавление `tocMobile` + `.tg-toc-desktop`.
- `internal/api/templates/ui_enhance.js` -- scrollspy с `IntersectionObserver` и переинициализацией на `htmx:afterSwap`, авто-сворачивание `.tg-toc-mobile`, перенесенный модуль композера `/t/{id}` с черновиками в `sessionStorage`, делегированные обработчики `[data-ann-add]` / `[data-ann-remove]`.
- `internal/api/templates/styles.css` -- стили `.tg-toc-mobile` / `.tg-toc-desktop` и `.tg-toc a.is-active`, стили `.tg-req-diff` / `.tg-req-diff-prev` / `.tg-req-diff-curr` и модификаторов `.tg-req-added` / `.tg-req-removed` / `.tg-req-changed`, стили `.tg-ann-row` / `.tg-ann-actions`.
- `internal/api/editorial_ui_test.go` -- автоматизированные тесты всех новых сценариев OpenSpec.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

- **2026-12-07 (Pass 1 -- Blind Hunter + Edge Case Hunter)**: `intent_gap=0, bad_spec=0, patch=1 (low=1), defer=1 (medium=1), reject=1`.
  - `patch (low)`: добавлена реинициализация `syncThemeButtons()`, `initTocScrollspy()`, `initThreadComposer()` на событие `htmx:historyRestore` в `ui_enhance.js` (вместе с `htmx:afterSwap`) + проверка `htmx:historyRestore` в `editorial_ui_test.go`.
  - `defer (medium)`: предсуществующее расхождение `JSON.stringify` vs `json.Marshal` для `<`, `>`, `&` в `store.HashReviewAnnotations` (выходит за рамки данного UI-изменения, контракт подписи `v2` заморожен).
  - `reject`: очистка черновика на `submit` соответствует утвержденной спецификации и предотвращает повторное заполнение формы после успешного редиректа.

## Verification Strategy

- Проверка компиляции и статического анализа: `go vet ./...`.
- Автоматизированные тесты Go (`go test -race ./internal/api/...`) с покрытием каждого `Scenario:` в `openspec/changes/ui-detail-pages-ergonomics/specs/action-pages/spec.md`:
  - `TestEditorialDetailPagesKickerAndAsideDedup` -- проверка разгрузки `.tg-kicker` и сохранения всех метаданных (включая бейдж исполнителя, автора, адресата, аудиторию, ревизию) в `.tg-aside` на `/p/{id}`, `/t/{id}`, `/r/{id}`, `/s/{slug}`.
  - `TestEditorialMobileTOCAndScrollspy` -- проверка рендера `<details class="tg-toc-mobile">` и `.tg-toc-desktop` на `/s/{slug}`, `/p/{id}`, `/t/{id}`, сохранения правила `h2`/`h3`-only без `h1`, наличия scrollspy и `htmx:afterSwap` в `ui_enhance.js` и responsive-правил в `styles.css`.
  - `TestEditorialReviewPageKeyCopyAndRequirementDiff` -- проверка `.tg-copyable` для Ed25519-ключа в `#key-reg-box` и `.tg-aside` (без `innerHTML`), структурированного diff `.tg-req-diff` (`Было`/`Стало`) и статус-модификаторов (`tg-req-added`, `tg-req-removed`, `tg-req-changed`) на `/r/{id}`.
  - `TestEditorialThreadComposerDraftAndNoInlineScript` -- проверка отсутствия inline `<script>` в `thread.html`, наличия `data-thread-composer` / `data-task-id` / `data-current-actor`, наличия логики `sessionStorage`-черновиков и `htmx:afterSwap` в `ui_enhance.js`, отсутствия сохранения токенов/CSRF, а также работы `POST /t/{id}/reply` без JS.
  - `TestEditorialMultipleReviewAnnotations` -- проверка разметки `.tg-ann-rows` / `.tg-ann-row` / `data-ann-add` / `data-ann-remove` на `/p/{id}` и `/r/{id}`, отправки нескольких `annotation_*` через `POST /p/{id}/respond` (с сохранением и отображением всех замечаний и fail-closed сканированием), а также поддержки массива `payload.annotations` при подписи `v2` на `/r/{id}`.
- Полный прогон регрессий: `go test -race ./...` и валидация OpenSpec: `ctx agent spec validate --dir . --change ui-detail-pages-ergonomics`.

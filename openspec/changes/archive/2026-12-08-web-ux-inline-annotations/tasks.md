# Tasks: web-ux-inline-annotations

## Phase 1: Markdown и SSR-разметка

- [x] **1.1 Извлечение безопасного `file_path` из info-string блоков кода в `internal/web/markdown.go`**
  - В `renderFencedCodeBlock` разобрать info-string fenced code block (`title=...`, `file=...`, `path=...` или безопасный второй токен пути) с валидацией по правилам `store.NormalizeReviewAnnotations` (<= 240 рун, без ведущих `/` и `~`, без `..`, `\`, `:`, пробелов и управляющих символов).
  - При валидном пути вывести `data-file-path="..."` на `.tg-codeblock` и экранированный `<span class="tg-codefile">` в `.tg-codehead`.
  - Добавить тесты в `internal/web/web_test.go` на валидные пути, экранирование и игнорирование небезопасных путей.
  - Проверка: `go test -race -v ./internal/web/...`

- [x] **1.2 Обновить шаблоны `internal/api/templates/action_page.html` и `internal/api/templates/review_page.html`**
  - В `action_page.html` добавить `data-annotatable="true"` на `<article class="tg-main-col">` только при `and (eq .Status "open") .CanRespond .AllowComment` и бейдж `<span class="tg-pill tg-ann-count" data-ann-count hidden>0</span>` в `<summary>` обеих веток `.tg-ann-box` (режимы `confirm` и `single`/`multi`).
  - В `review_page.html` добавить `data-annotatable="true"` на `<article class="tg-main-col">` только при `.CanSign`, добавить `id` и `data-ann-req="{{.Key}}"` на `.tg-req-item`, стабильные `id` на заголовках секций ревью и бейдж `[data-ann-count]` в `<summary>` блока `#ann-box`.
  - Сохранить безскриптовую работу формы `.tg-ann-box` на `/p/{id}` и без изменений оставить протокол подписи `sdd-harness/chat-confirmation/v2` в `review_page.html`.
  - Проверка: `go test -race -run TestEditorial ./internal/api/...`

## Phase 2: Vanilla JS и стили Click-to-Annotate

- [x] **2.1 Реализовать Click-to-Annotate, живой счетчик и навигацию в `internal/api/templates/ui_enhance.js`**
  - Добавить идемпотентную `initInlineAnnotations()` (вызываемую при старте и из `reinitEnhancedUI()` на `htmx:afterSwap` и `htmx:historyRestore`), работающую только при наличии `[data-annotatable="true"]` и `[data-ann-rows]`.
  - Вставлять кнопки `+ Замечание` (`[data-ann-trigger]`) через `document.createElement` + `textContent` возле `.tg-req-item[data-ann-req]`, заголовков `h2[id]`/`h3[id]` (вне `#decision-section`, `#sign-section`, `#sources-section`) и в `.tg-codehead` блоков `.tg-codeblock`.
  - Реализовать переиспользование пустой или добавление новой `.tg-ann-row` (с соблюдением `data-ann-max="50"`), автоподстановку `requirement_ref` (<= 64 рун) и/или `file_path` (<= 240 рун, безопасный относительный путь), раскрытие `.tg-ann-box`, прокрутку и фокус в `[data-ann-field="comment"]`.
  - Обновить `syncAnnBox(box)` для живого подсчета непустых замечаний в `[data-ann-count]`, синхронизации бейджей `[data-ann-target-count]` на аннотированных фрагментах (клик переходит к строке замечания) и кнопки возврата `[data-ann-jump]` в строке замечания.
  - Добавить стили в `internal/api/templates/styles.css` для `.tg-inline-ann-btn`, `.tg-codehead-actions`, `.tg-codefile`, `.tg-ann-count`, `.tg-ann-target-badge`, `.tg-ann-jump` и `.is-ann-highlight` (светлая и темная темы, адаптив).
  - Проверка: `go test -race -run TestEditorial ./internal/api/...`

## Phase 3: Автоматизированные тесты и финальная верификация

- [x] **3.1 Добавить автоматизированные тесты для всех сценариев OpenSpec в `internal/api/editorial_ui_test.go`**
  - Покрыть сценарии: права доступа (`open`+`CanRespond`+`AllowComment` vs `closed`/`answered`/`viewer`/`AllowComment=false` на `/p/{id}`; `CanSign=true` vs `CanSign=false` на `/review/{id}` и `/r/{id}`).
  - Покрыть разметку `data-ann-req`, `h2`/`h3` с `id`, `data-file-path` в `.tg-codeblock`, `[data-ann-count]` в `<summary>`, обработчики `ui_enhance.js` (`initInlineAnnotations`, `data-ann-trigger`, `data-ann-count`, `data-ann-jump`, отсутствие `innerHTML`).
  - Покрыть сохранение безскриптовой отправки `/p/{id}/respond`, fail-closed блокировку секретов/PII и канонический SHA-256 `annotations[]` при подписи `sdd-harness/chat-confirmation/v2` на `/review/{id}` и `/r/{id}`.
  - Проверка: `go vet ./... && go test -race ./...`

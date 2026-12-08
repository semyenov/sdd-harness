# Design: web-ux-inline-annotations

## Architecture

Решение строится как слой прогрессивного улучшения поверх уже существующей формы структурированных замечаний (`.tg-ann-box` + `[data-ann-rows]` + `.tg-ann-row`) на `/p/{id}` и `/review/{id}` (`/r/{id}`), не меняя серверные эндпоинты сохранения и протокол подписи `sdd-harness/chat-confirmation/v2`.

### 1. Серверная разметка (Pure-Go SSR)

- **Права аннотирования (`data-annotatable="true"`):**
  - В `internal/api/templates/action_page.html` атрибут `data-annotatable="true"` добавляется на `<article class="tg-main-col">` только при условии `and (eq .Status "open") .CanRespond .AllowComment`. На закрытых, уже отвеченных страницах, для `viewer`, нецелевого адресата или при `AllowComment=false` атрибут не выводится.
  - В `internal/api/templates/review_page.html` атрибут `data-annotatable="true"` добавляется на `<article class="tg-main-col">` только при условии `.CanSign`.
- **Метаданные целей аннотирования:**
  - В `internal/api/templates/review_page.html`:
    - Каждый элемент списка требований `{{range .Requirements}}` получает стабильный `id` (безопасный DOM-идентификатор, например `req-{{.Key}}` или с уникальным суффиксом) и атрибут `data-ann-req="{{.Key}}"`.
    - Заголовки секций в теле предмета решения (`h2`/`h3` в секции `Предмет решения`, `Открытые вопросы`, `Основание решения (источники)`) получают стабильные атрибуты `id` (`sec-review-subject`, `sec-review-questions`, `sec-review-sources`).
  - В `internal/web/markdown.go`:
    - В `renderFencedCodeBlock` разбирается полная строка info-string fenced-блока (`n.Info.Value(source)`). Первое слово остается языком подсветки (`lang`). Среди оставшихся токенов ищется безопасный относительный путь файла (`title=<path>`, `file=<path>`, `path=<path>`, в кавычках или без, либо второй токен, похожий на относительный путь).
    - Извлеченный путь проверяется хелпером `isSafeAnnotationFilePath(path)` по тем же ограничениям, что и `store.NormalizeReviewAnnotations`: длина <= 240 рун, не начинается с `/` или `~`, не содержит `..`, `\`, `:`, пробелов или управляющих символов.
    - При прохождении проверки на `<div class="tg-codeblock">` добавляется `data-file-path="<html.EscapeString(path)>"`, а в `.tg-codehead` рядом с `.tg-codelang` выводится безопасное имя файла `<span class="tg-codefile">...</span>`. Небезопасные значения молча игнорируются и не попадают в HTML.
- **Живой счетчик в `<summary>`:**
  - В `internal/api/templates/action_page.html` (в обеих ветках `confirm` и `single`/`multi`) и в `internal/api/templates/review_page.html` внутри `<summary>` элемента `.tg-ann-box` добавляется бейдж `<span class="tg-pill tg-ann-count" data-ann-count hidden>0</span>`.

### 2. Клиентский слой (Vanilla JS в `ui_enhance.js`)

- Функция `initInlineAnnotations()` вызывается при загрузке скрипта и внутри `reinitEnhancedUI()` (события `htmx:afterSwap` и `htmx:historyRestore`). Повторный вызов идемпотентен (проверяет наличие уже вставленных `[data-ann-trigger]` и не создает дубликаты).
- Если на странице нет контейнера `[data-annotatable="true"]` или отсутствует `.tg-ann-box [data-ann-rows]`, функция немедленно завершается и ничего не вставляет.
- **Размещение кнопок `+ Замечание`:**
  - Требования `.tg-req-item[data-ann-req]`: кнопка `+ Замечание` (`button[type="button"][data-ann-trigger]`) добавляется в шапку `.tg-req-key` с `data-ann-req` и `data-ann-source-id`.
  - Заголовки `h2[id], h3[id]` внутри `.tg-body` и `.tg-section` (исключая `#decision-section`, `#sign-section` и `#sources-section`): кнопка `+ Замечание` добавляется в конец заголовка; при извлечении текста заголовка текст встроенных кнопок исключается. Если в тексте заголовка присутствует безопасный относительный путь файла (например `internal/api/server.go`), он подставляется в `file_path`, а текст заголовка (или обнаруженный ключ требования, например `R1`, усеченный до 64 рун) -- в `requirement_ref`.
  - Блоки кода `.tg-codeblock`: кнопка `+ Замечание` добавляется в `.tg-codehead` рядом с кнопкой `Копировать` (в группе `.tg-codehead-actions`). В `file_path` подставляется `data-file-path` (с повторной проверкой на допустимость); если `file_path` отсутствует, в `requirement_ref` подставляется текст ближайшего предшествующего заголовка `h2[id]`/`h3[id]` (усеченный до 64 рун).
- **Синхронизация с существующей формой `data-ann-rows`:**
  - Клик по `[data-ann-trigger]` вызывает `openAnnotationForTarget({ filePath, reqRef, sourceID, label })`:
    1. Раскрывает `details.tg-ann-box` (`box.open = true`).
    2. Ищет первую полностью пустую строку `.tg-ann-row` (все 4 поля пустые). Если пустой строки нет и число строк меньше `data-ann-max` (50), клонирует первую строку (очищая значения и `id`), добавляет в `[data-ann-rows]`. Если лимит 50 достигнут, прокручивает к `.tg-ann-box` и не превышает лимит.
    3. Заполняет `[data-ann-field="file_path"]` и `[data-ann-field="requirement_ref"]`, сохраняет `data-ann-source-id` на `.tg-ann-row` и добавляет/обновляет кнопку быстрого возврата к фрагменту (`data-ann-jump`).
    4. Вызывает `syncAnnBox(box)`, плавно прокручивает к строке и переводит фокус на `[data-ann-field="comment"]`.
- **Живой счетчик и быстрая навигация/удаление:**
  - `syncAnnBox(box)` подсчитывает количество непустых `.tg-ann-row` (строк, где заполнено хотя бы одно из 4 полей), обновляет `[data-ann-count]` (скрывает при `0`, показывает число при `> 0`) и синхронизирует бейджи `[data-ann-target-count]` рядом с аннотированными фрагментами.
  - Клик по бейджу `[data-ann-target-count]` раскрывает `.tg-ann-box`, прокручивает к соответствующей `.tg-ann-row` и фокусирует ее поле комментария, где пользователь может сразу отредактировать или удалить замечание кнопкой `[data-ann-remove]`.
  - Клик по `[data-ann-jump]` внутри `.tg-ann-row` плавно прокручивает к исходному элементу по `data-ann-source-id` и кратко подсвечивает его классом `.is-ann-highlight`.
  - Делегированные обработчики `input` внутри `[data-ann-rows]` и `click` на `[data-ann-add]` / `[data-ann-remove]` вызывают `syncAnnBox(box)` в реальном времени.

### 3. Безопасность и совместимость

- **Канонический SHA-256 на `/review/{id}` (`/r/{id}`):** inline-скрипт подписания в `review_page.html` без изменений собирает все непустые `#ann-box .tg-ann-row` и формирует массив `payload.annotations` с полями `file_path`, `line_range`, `requirement_ref`, `comment`, вычисляя `SHA-256(JSON.stringify(payload.annotations))` для `sdd-harness/chat-confirmation/v2`. Дополнительные `data-*` атрибуты на `.tg-ann-row` и кнопки `[data-ann-jump]` не влияют на сериализацию.
- **Fail-closed сканирование секретов/PII:** серверная обработка в `handleRespondActionPage` (`validateAndScanAnnotationsDetailed`) и `handleConfirmDecision` остается неизменной и по-прежнему отклоняет секреты/PII с `422 Unprocessable Entity` без отражения отклоненных значений в HTML.
- **Без XSS и без нарушений CSP:** все DOM-узлы в `ui_enhance.js` создаются через `document.createElement` + `textContent`; в `action_page.html` не добавляется inline `<script>`.

## Code Map

- `internal/web/markdown.go` -- извлечение и безопасная валидация опционального `file_path` из info-string fenced code block в `renderFencedCodeBlock`, вывод `data-file-path` и `.tg-codefile` в `.tg-codehead`.
- `internal/web/web_test.go` -- модульные тесты разбора info-string и блокировки небезопасных путей (`../`, `/etc/passwd`, `C:\...`, `~`, `:`).
- `internal/api/templates/action_page.html` -- добавление `data-annotatable="true"` при `Status=="open" && CanRespond && AllowComment` и бейджа счетчика `[data-ann-count]` в `<summary>` обеих веток `.tg-ann-box`.
- `internal/api/templates/review_page.html` -- добавление `data-annotatable="true"` при `CanSign`, атрибутов `id`/`data-ann-req` на `.tg-req-item`, `id` на заголовках секций ревью и бейджа `[data-ann-count]` в `<summary>` блока `#ann-box`.
- `internal/api/templates/ui_enhance.js` -- реализация `initInlineAnnotations()`, делегированных обработчиков `[data-ann-trigger]`, `[data-ann-jump]`, `[data-ann-target-count]`, живого подсчета в `syncAnnBox(box)` на событиях `input`/`click` и вызова в `reinitEnhancedUI()`.
- `internal/api/templates/styles.css` -- стили для кнопок `.tg-inline-ann-btn`, группы `.tg-codehead-actions`, `.tg-codefile`, живого бейджа `.tg-ann-count`, бейджа на цели `.tg-ann-target-badge`, кнопки `.tg-ann-jump` и подсветки `.is-ann-highlight` (с поддержкой светлой/темной темы и мобильного макета).
- `internal/api/editorial_ui_test.go` -- автоматизированные тесты SSR-разметки, прав доступа, прогрессивного улучшения, разбора `data-file-path`, наличия обработчиков в `ui_enhance.js`, fail-closed сканирования и канонического SHA-256 `annotations[]`.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->
- Pass 1 (Blind Hunter + Edge Case Hunter): `intent_gap=0, bad_spec=0, patch=7, defer=0, reject=0`.
  - `styles.css` (HIGH): добавлено правило `.tg-ann-count[hidden], .tg-ann-target-badge[hidden] { display: none; }`, чтобы `.tg-pill { display: inline-flex; }` не перекрывал `[hidden]`.
  - `internal/web/markdown.go` + `web_test.go` (MEDIUM): поддержан info-string fenced code block без языка, когда `tokens[0]` начинается с `title=`/`file=`/`path=` (`lang = ""`, извлекается `data-file-path`).
  - `ui_enhance.js` (`extractPathFromHeading`, MEDIUM): усилена эвристика распознавания пути в заголовках (требуется ASCII-путь с расширением файла или известным именем `Makefile`/`Dockerfile`/`go.mod`/`go.sum`, чтобы не ловить `UI/UX`, `HTTP/2`, `Вход/выход`).
  - `review_page.html` (MEDIUM): после успешной подписи снимается `data-annotatable` с `.tg-main-col` и удаляются `.tg-inline-ann-controls`; на секцию источников добавлен `id="sources-section"`.
  - `ui_enhance.js` (`syncAnnBox` и клонирование строк, LOW): при ручной очистке всех полей `.tg-ann-row` снимается `data-ann-source-id` и удаляется `[data-ann-jump]`; при клонировании `rows[0]` очищаются `aria-invalid`, `aria-describedby`, `autofocus`.
  - `editorial_ui_test.go`: добавлена проверка `.tg-ann-count[hidden]` / `display: none` в `styles.css`.

## Verification Strategy

- Модульные тесты `go test -race ./internal/web/...` для проверки безопасного извлечения `data-file-path` из fenced code blocks и отклонения небезопасных путей.
- Интеграционные HTTP/SSR тесты `go test -race ./internal/api/...`:
  - Проверка наличия `data-annotatable="true"` и `[data-ann-count]` на открытых `/p/{id}` (`CanRespond && AllowComment`) и `/review/{id}` / `/r/{id}` (`CanSign=true`).
  - Проверка отсутствия `data-annotatable="true"` на закрытых/отвеченных `/p/{id}`, при `AllowComment=false`, для роли `viewer` и на `/review/{id}` без `CanSign`.
  - Проверка наличия `data-ann-req` на `.tg-req-item`, `id` на заголовках секций и `data-file-path` на `.tg-codeblock`.
  - Проверка встроенного `ui_enhance.js` на наличие `initInlineAnnotations`, `[data-ann-trigger]`, `[data-ann-count]`, `[data-ann-jump]`, реинициализации на `htmx:afterSwap` и отсутствия `innerHTML`.
  - Проверка сохранения безскриптовой отправки `POST /p/{id}/respond`, fail-closed блокировки секретов/PII и канонической подписи `sdd-harness/chat-confirmation/v2` на `/review/{id}` и `/r/{id}`.
- Полная проверка проекта `go vet ./...`, `go test -race ./...` и валидация OpenSpec (`ctx agent spec validate`).

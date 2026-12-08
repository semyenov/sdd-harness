# Proposal: web-ux-inline-annotations

## Why

На страницах принятия решений `/p/{id}` и формального согласования `/review/{id}` (`/r/{id}`) форма структурированных замечаний `annotations[]` находится внизу страницы внутри свернутого `<details class="tg-ann-box">`. При ревью длинной спецификации, перечня требований (`tg-req-item`) или фрагментов кода (`.tg-codeblock`) ревьюеру приходится вручную прокручивать страницу вниз, раскрывать блок аннотаций и вручную перепечатывать ключ требования (`requirement_ref`) или путь к файлу (`file_path`). Это замедляет ревью и повышает риск опечаток в привязках замечаний.

Контекстное аннотирование по клику (Click-to-Annotate) позволяет оставлять структурированные замечания прямо рядом с требованиями, заголовками секций и блоками кода, автоматически подставляя `requirement_ref` и/или `file_path` в существующую форму `data-ann-rows`, показывая живой счетчик замечаний и сохраняя полную обратную совместимость с безскриптовой отправкой и каноническим SHA-256 форматом `annotations[]`.

## What Changes

- Расширяется capability `action-pages` (`openspec/changes/web-ux-inline-annotations/specs/action-pages/spec.md`):
  - На `/p/{id}` (когда страница открыта, `CanRespond=true` и `AllowComment=true`) и `/review/{id}` / `/r/{id}` (когда `CanSign=true`) контент помечается серверным маркером `data-annotatable="true"`, а элементы требований на `/review/{id}` получают стабильные идентификаторы и `data-ann-req="<Key>"`.
  - В рендерере Markdown (`internal/web/markdown.go`) для fenced-блоков кода извлекается опциональный безопасный относительный путь файла из info-string (`title=...`, `file=...`, `path=...` или безопасный токен пути) с проверкой по правилам `store.NormalizeReviewAnnotations` и выводом в `data-file-path` на `.tg-codeblock`.
  - В `ui_enhance.js` реализуется прогрессивное улучшение Click-to-Annotate: возле требований (`.tg-req-item[data-ann-req]`), заголовков секций (`h2[id]`, `h3[id]` вне секций формы решения/подписи) и блоков кода (`.tg-codeblock`) появляются кнопки `+ Замечание`.
  - Клик по `+ Замечание` раскрывает `.tg-ann-box`, переиспользует пустую или добавляет новую строку `.tg-ann-row` в `[data-ann-rows]` (с соблюдением `data-ann-max="50"`), автоподставляет `requirement_ref` и/или `file_path`, связывает строку с исходным фрагментом (`data-ann-source-id`) и переводит фокус в поле комментария `[data-ann-field="comment"]`.
  - В заголовке `<summary>` блока `.tg-ann-box` отображается живой счетчик добавленных непустых замечаний (`[data-ann-count]`), рядом с аннотированными фрагментами отображается счетчик привязанных замечаний с быстрым переходом к строке в форме, а в строке сохраняется быстрый переход к фрагменту (`data-ann-jump`) и удаление замечания (`data-ann-remove`) до отправки.

## Boundaries & Constraints

- **Always:**
  - Использовать исключительно чистый Go (`html/template`, `internal/web/markdown.go`) и vanilla JS в `internal/api/templates/ui_enhance.js` + CSS в `internal/api/templates/styles.css` без Node.js/TypeScript/внешних CDN.
  - Сохранять полное progressive enhancement: без JavaScript существующая форма `.tg-ann-box` / `data-ann-rows` на `/p/{id}` продолжает работать штатно, а неработающие JS-кнопки `+ Замечание` не рендерятся в статическом HTML.
  - Показывать кнопки `+ Замечание` и маркер `data-annotatable="true"` строго при наличии прав на ответ/подпись (`Status == "open" && CanRespond && AllowComment` на `/p/{id}`; `CanSign == true` на `/review/{id}` и `/r/{id}`).
  - Сохранять неизменным канонический формат `annotations[]`, вычисление SHA-256 для `sdd-harness/chat-confirmation/v2` на `/review/{id}` (`/r/{id}`), проверку `store.NormalizeReviewAnnotations` (лимиты 240/64/1000 рун, запрет абсолютных путей, `..`, `\`, `:`, управляющих символов) и fail-closed сканирование секретов/PII через `Scanner.SanitizeForIngestion`.
  - Создавать DOM-элементы в `ui_enhance.js` исключительно через `document.createElement` и `textContent` (без `innerHTML`), соблюдая строгий `Content-Security-Policy` и идемпотентную реинициализацию на `htmx:afterSwap` / `htmx:historyRestore`.
- **Ask First:**
  - Изменение схемы БД, формата `ReviewAnnotation`, протокола подписи `sdd-harness/chat-confirmation/v2` или HTTP API контрактов `POST /p/{id}/respond` и `POST /api/v1/tasks/{id}/workflow/decision/confirm`.
  - Добавление серверного хранения черновиков замечаний или изменение правил `store.NormalizeReviewAnnotations`.
- **Never:**
  - Не добавлять Node.js/SPA зависимости, inline `<script>` в `action_page.html` или внешние ресурсы.
  - Не обходить fail-closed сканирование секретов/PII, CSRF-проверку, `page_sha256` или ACL-ограничения.
  - Не сохранять CSRF-токены, cookie или секреты в `localStorage`/`sessionStorage` и не вставлять неэкранированный HTML из Markdown или атрибутов.

## Non-Goals

- Изменение бэкенд-валидации, миграций БД или JSON-схемы `annotations[]`.
- Построчное выделение произвольных диапазонов строк внутри `<pre><code>` (поле `line_range` остается доступным для ручного ввода в `.tg-ann-row`).
- Аннотирование на страницах без формы отправки замечаний (`/specs`, `/s/{slug}`, `/t/{id}`, `/inbox`, закрытых или уже отвеченных `/p/{id}`, `/review/{id}` без `CanSign`).

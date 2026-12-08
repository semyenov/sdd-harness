# Capability: action-pages

## ADDED Requirements

### Requirement: Контекстные кнопки `+ Замечание` (Click-to-Annotate) по тексту на `/p/{id}` и `/review/{id}` с контролем прав
When `control-plane` renders an open `/p/{id}` page where `CanRespond=true` and `AllowComment=true`, or a `/review/{id}` (`/r/{id}`) page where `CanSign=true`, it SHALL mark the main content container with `data-annotatable="true"`, expose requirement keys (`data-ann-req`) and stable section heading IDs (`h2[id]`, `h3[id]`), extract optional safe relative file paths from fenced code block info-strings into `data-file-path` on `.tg-codeblock` (enforcing `store.NormalizeReviewAnnotations` path-safety constraints), and progressively inject `+ Замечание` (`[data-ann-trigger]`) buttons via `ui_enhance.js` next to requirements (`.tg-req-item`), section headings (`h2[id]`/`h3[id]` outside decision/sign/sources sections), and code blocks (`.tg-codeblock`) without rendering non-functional JS buttons in static HTML and without enabling `data-annotatable` on read-only, closed, answered, or `AllowComment=false` pages.

#### Scenario: Разметка и прогрессивные кнопки `+ Замечание` доступны только при наличии прав на ответ/подпись
- **GIVEN** открытая страница действия `/p/{id}` (`AllowComment=true`), закрытая или отвеченная страница `/p/{id}`, страница с `AllowComment=false`, а также страница согласования `/review/{id}?snapshot=<sha>` (`/r/{id}?snapshot=<sha>`) для назначенного администратора (`CanSign=true`) и для участника без права подписи (`CanSign=false`)
- **WHEN** пользователи открывают эти страницы с валидной cookie-сессией `sdd_session`
- **THEN** `data-annotatable="true"` присутствует на открытой `/p/{id}` для пользователя с `CanRespond=true` и `AllowComment=true` и на `/review/{id}` (`/r/{id}`) при `CanSign=true`, отсутствует для `viewer`, нецелевого адресата, при `AllowComment=false`, на закрытой/отвеченной `/p/{id}` и при `CanSign=false`; элементы требований на `/review/{id}` содержат `data-ann-req="<Key>"`, а `ui_enhance.js` содержит идемпотентную инициализацию `initInlineAnnotations` (с реинициализацией на `htmx:afterSwap`) и создает кнопки `[data-ann-trigger]` через DOM API без `innerHTML`.

#### Scenario: Безопасное извлечение `data-file-path` из заголовка блока кода в Markdown
- **GIVEN** Markdown-содержимое страницы `/p/{id}` содержит fenced code block с валидным относительным путем (`go title=internal/api/action_pages.go`) и fenced code block с небезопасным путем (`go title=../../etc/passwd` или `go file=/etc/passwd`)
- **WHEN** `control-plane` рендерит страницу через `RenderEditorialMarkdown`
- **THEN** первый `.tg-codeblock` содержит атрибут `data-file-path="internal/api/action_pages.go"` и отображает путь в `.tg-codehead`, а второй `.tg-codeblock` не получает атрибут `data-file-path` и не нарушает правила `store.NormalizeReviewAnnotations`.

### Requirement: Автоподстановка контекста в `data-ann-rows`, живой счетчик и быстрый переход/удаление замечаний с сохранением канонического SHA-256 и fail-closed защиты
When a user activates a `+ Замечание` (`[data-ann-trigger]`) control on an annotatable `/p/{id}` or `/review/{id}` (`/r/{id}`) page, `ui_enhance.js` SHALL expand `.tg-ann-box`, reuse an empty `.tg-ann-row` or append a new row within `data-ann-max="50"`, pre-fill `requirement_ref` (truncated to at most 64 runes, such as `R1` or section heading text) and/or safe `file_path` (at most 240 runes), focus `[data-ann-field="comment"]`, maintain a live count of non-empty annotations in `[data-ann-count]` inside `<summary>` and target badges `[data-ann-target-count]`, and provide quick jump between the annotated fragment and its row (`[data-ann-jump]`) plus row removal (`[data-ann-remove]`), while preserving no-JS form submission on `/p/{id}`, fail-closed secrets/PII scanning, and canonical SHA-256 `annotations[]` signing (`sdd-harness/chat-confirmation/v2`) on `/review/{id}` (`/r/{id}`).

#### Scenario: Клик по `+ Замечание`, живой счетчик, быстрый переход и удаление до отправки
- **GIVEN** открытая аннотируемая страница `/p/{id}` или `/review/{id}?snapshot=<sha>` с контейнером `.tg-ann-box [data-ann-rows]` и бейджем `[data-ann-count]` в `<summary>`
- **WHEN** ревьюер нажимает `+ Замечание` у требования `R1`, заголовка секции `h2[id]` или блока кода `.tg-codeblock[data-file-path="internal/api/server.go"]`, вводит текст замечания, а затем использует переход к фрагменту или удаление строки
- **THEN** `<summary>` содержит элемент `[data-ann-count]`, логика `ui_enhance.js` раскрывает `.tg-ann-box`, автоподставляет `requirement_ref` (<= 64 рун) и/или `file_path` (<= 240 рун), переводит фокус в `[data-ann-field="comment"]`, обновляет счетчик `[data-ann-count]` и бейдж цели при вводе/добавлении/удалении строк и поддерживает быстрый переход между фрагментом и строкой замечания до отправки формы.

#### Scenario: Сохранение безскриптовой отправки, fail-closed сканирования и канонического SHA-256 `annotations[]`
- **GIVEN** открытая страница `/p/{id}` (`AllowComment=true`) и ожидающее согласование `/review/{id}?snapshot=<sha>` (`CanSign=true`)
- **WHEN** пользователь отправляет форму `POST /p/{id}/respond` без JavaScript с заполненной базовой строкой замечания, затем пытается отправить замечание с секретом/PII, а на `/review/{id}` подписывает решение с несколькими замечаниями через `POST /api/v1/tasks/{id}/workflow/decision/confirm`
- **THEN** безскриптовая отправка `/p/{id}/respond` сохраняет замечание и перенаправляет `303 See Other`, замечание с секретом/PII блокируется fail-closed с `422 Unprocessable Entity` без отражения секрета в HTML, а `/review/{id}` формирует подпись `sdd-harness/chat-confirmation/v2` по каноническому `SHA-256(JSON.stringify(payload.annotations))` без искажения формата `annotations[]`.

# Capability: action-pages

## ADDED Requirements

### Requirement: Разгрузка верхнего tg-kicker на детальных страницах без дублирования метаданных с tg-aside
When an authenticated user opens a detail page (`GET /p/{id}`, `GET /t/{id}`, `GET /r/{id}`, or `GET /s/{slug}`), `control-plane` SHALL render a concise `.tg-kicker` header containing only primary navigation back-link and essential status context (plus gate level badge on `/p/{id}` and task key on `/t/{id}`), SHALL NOT duplicate secondary metadata or action links that already appear in `.tg-aside`, and SHALL display all secondary metadata (including author with executor badge, recipient, creation time, audience, task version, revision, and reviewer) inside the `.tg-aside` summary card while preserving strict `Content-Security-Policy` and `Cache-Control: no-store`.

#### Scenario: Компактный tg-kicker на /p/{id} и /t/{id} с полными метаданными в tg-aside
- **GIVEN** командная задача `T1` с версией `v2` и открытая страница действия `/p/{id}` уровня `L2` от агента `dev-1` (`Агент · agy`) для `admin-1` с привязкой к `T1` и ссылкой на тред
- **WHEN** авторизованный участник открывает `GET /p/{id}` и `GET /t/{T1}`
- **THEN** на `/p/{id}` верхний `.tg-kicker` содержит ссылку возврата, статус и бейдж `L2`, но не дублирует `TaskLabel`, `RefLabel`, `AudienceLabel`, `Автор`, `Кому`, `CreatedAt` и ссылки `Тред задачи`/`Согласование /r`, а все эти поля (включая `Агент · agy`) отображаются в `.tg-aside`; на `/t/{T1}` верхний `.tg-kicker` содержит ссылку возврата, ключ задачи и статус, а версия `v2` и метка доступа отображаются в `.tg-aside`.

#### Scenario: Компактный tg-kicker на /r/{id} и /s/{slug} без дублирования ревизии и принимающего
- **GIVEN** ожидающее согласование `/r/{id}?snapshot=<sha>` с ревизией и принимающим, а также опубликованная спецификация `/s/{slug}` с ревизией
- **WHEN** авторизованный участник открывает `GET /r/{id}?snapshot=<sha>` и `GET /s/{slug}`
- **THEN** верхний `.tg-kicker` на `/r/{id}` содержит только ссылку возврата и статус без повторения ревизии и имени принимающего, а верхний `.tg-kicker` на `/s/{slug}` содержит только ссылку возврата и статус без повторения `rev`, при этом ревизия и принимающий сохранены в `.tg-aside`.

### Requirement: Единый мобильный сворачиваемый TOC и scrollspy на страницах /s/{slug}, /p/{id} и /t/{id}
When `control-plane` renders `/s/{slug}`, `/p/{id}`, or `/t/{id}` with a non-empty `TOC`, it SHALL render a unified collapsible mobile table of contents (`<details class="tg-toc-mobile">`, collapsed by default without requiring JavaScript, displaying section count in `<summary>`, visible below `1040px` and hidden on desktop) alongside the desktop `.tg-aside` navigation (`<nav class="tg-aside-card tg-toc-desktop" aria-label="Оглавление">` containing `<ul class="tg-toc">` with `h2`/`h3` headings only), and the embedded `ui_enhance.js` SHALL provide scrollspy highlighting (`.is-active` and `aria-current="location"`) across `/s/{slug}`, `/p/{id}`, and `/t/{id}` with clean re-initialization on `htmx:afterSwap`.

#### Scenario: Единый сворачиваемый мобильный TOC на /s/{slug}, /p/{id} и /t/{id} без зависимости от JS
- **GIVEN** спецификация `/s/{slug}`, страница действия `/p/{id}` и задача `/t/{id}`, содержащие заголовки `##` и `###` (а спецификация также содержит `# Overview`)
- **WHEN** авторизованный пользователь открывает `GET /s/{slug}`, `GET /p/{id}` и `GET /t/{id}`
- **THEN** каждая из трех страниц содержит свернутый по умолчанию `<details class="tg-toc-mobile">` со счетчиком разделов и десктопный `<nav class="tg-aside-card tg-toc-desktop">` с `class="tg-toc"` (содержащий только `h2`/`h3` без `Overview`), а `styles.css` скрывает `.tg-toc-mobile` на десктопе и переключает видимость на `.tg-toc-mobile` при `@media (max-width: 1039px)`.

#### Scenario: Scrollspy в ui_enhance.js подсвечивает активный раздел и переинициализируется после hx-boost
- **GIVEN** встроенные ассеты `ui_enhance.js` и `styles.css` на детальных страницах с оглавлением
- **WHEN** пользователь прокручивает документ или переходит между страницами через `hx-boost` (`htmx:afterSwap`)
- **THEN** `ui_enhance.js` содержит логику scrollspy (отслеживание заголовков, выставление `.is-active` и `aria-current="location"`, отключение предыдущего наблюдателя на `htmx:afterSwap` и закрытие `.tg-toc-mobile` при клике по якорной ссылке), а `styles.css` задает стили для активного пункта оглавления.

### Requirement: Копируемый публичный Ed25519-ключ браузера и структурированный diff требований на /r/{id}
When an authenticated reviewer opens `GET /r/{id}?snapshot=<sha>` (or `GET /review/{id}?snapshot=<sha>`), `control-plane` SHALL render the browser public Ed25519 key using an accessible `<button type="button" class="tg-copyable" data-copy-text="...">` control both in the key-registration notice (`#key-reg-box` when the key is unbound or mismatched) and in the `.tg-aside` summary card (when a browser key is present) using safe DOM construction without `innerHTML` and without storing private keys in `localStorage`/`sessionStorage`, and SHALL render requirement changes with semantic status classes (`tg-req-added`, `tg-req-removed`, `tg-req-changed`, `tg-req-unchanged`) and a structured `.tg-req-diff` block (`.tg-req-diff-prev` "Было" and `.tg-req-diff-curr` "Стало") instead of a flat `Ранее:` line.

#### Scenario: Публичный Ed25519-ключ браузера копируется через tg-copyable без innerHTML
- **GIVEN** командная задача с ожидающим решением `workflow.Pending`, открытая администратором-принимающим по `GET /r/{id}?snapshot=<sha>` с cookie `sdd_session`
- **WHEN** сервер рендерит страницу согласования
- **THEN** HTML содержит скрытую строку `#browser-key-row` с кнопкой `#browser-key-copy` (`class="tg-copyable"`), скрипт привязки ключа создает кнопку `class="tg-copyable"` с `data-copy-text` внутри `#key-reg-box` через `createElement`/`textContent` без использования `innerHTML`, а приватный ключ остается неэкспортируемым в IndexedDB `sdd-reviewer-keys`.

#### Scenario: Структурированный визуальный diff требований на /r/{id} вместо плоского "Ранее:"
- **GIVEN** командная задача с утвержденной версией (`R1`, `R2`) и ожидающей утверждения новой версией, в которой `R1` изменено, `R2` удалено, а `R3` добавлено
- **WHEN** принимающий открывает `GET /r/{id}?snapshot=<sha>`
- **THEN** в HTML элементы списка требований имеют семантические классы `tg-req-changed`, `tg-req-removed` и `tg-req-added`, для измененного `R1` рендерится структурированный блок `class="tg-req-diff"` с подблоками `class="tg-req-diff-prev"` ("Было") и `class="tg-req-diff-curr"` ("Стало") вместо плоской строки `Ранее:`, а в `styles.css` определены стили этих блоков с использованием переменных темы.

### Requirement: Сохранение черновика ответа в sessionStorage и вынос логики композера /t/{id} в ui_enhance.js
When `control-plane` renders `GET /t/{id}` with reply permissions (`CanReply=true`), it SHALL omit any inline `<script>` inside `thread.html`, expose task and actor context via data attributes (`data-thread-composer`, `data-task-id`, `data-current-actor`) on the reply form, handle reply delivery hints, quote-reply actions, and parent clearing inside `ui_enhance.js` with `htmx:afterSwap` support, persist and restore the user's draft (`body_markdown`, `recipient_actor_id`, `kind`, `parent_id`, quote banner label) in `sessionStorage` keyed by task ID (`sdd_thread_draft_v1:<task_id>`) without ever storing auth tokens or CSRF tokens, and keep `POST /t/{id}/reply` fully functional without JavaScript.

#### Scenario: Композер /t/{id} без inline-скрипта с сохранением черновика в sessionStorage и поддержкой hx-boost
- **GIVEN** командная задача `T1` и авторизованный участник с правом ответа
- **WHEN** участник открывает `GET /t/{T1}`
- **THEN** секция `#reply-box` не содержит встроенного тега `<script>`, форма ответа содержит `data-thread-composer`, `data-task-id="<T1>"` и `data-current-actor`, а встроенный `ui_enhance.js` содержит обработчики цитирования `.tg-quote-btn[data-parent]`, подсказки `#reply-delivery-hint`, сохранения/восстановления/очистки черновика в `sessionStorage` по префиксу `sdd_thread_draft_v1:` и реинициализацию на `htmx:afterSwap`.

#### Scenario: Работоспособность формы /t/{id}/reply без JavaScript и отсутствие утечек токенов
- **GIVEN** командная задача `T1` и браузер с отключенным JavaScript
- **WHEN** авторизованный участник отправляет стандартную HTML-форму `POST /t/{T1}/reply` с `_csrf`, `body_markdown` и `kind=reply`
- **THEN** сообщение сохраняется в треде задачи с перенаправлением `303 See Other`, а логика черновиков в `ui_enhance.js` не сохраняет `_csrf`, `sdd_session` или токены авторизации в `sessionStorage`.

### Requirement: Множественные структурированные замечания annotations[] на /p/{id} и /r/{id} с graceful degradation
When `control-plane` renders an open commentable `/p/{id}` (`AllowComment=true`, modes `confirm`, `single`, `multi`) or a signable `/r/{id}` (`CanSign=true`), it SHALL render a repeatable annotations container (`.tg-ann-rows` with `data-ann-rows` and `data-ann-max="50"`) containing at least one ready `.tg-ann-row` input group (ensuring graceful degradation without JavaScript on `/p/{id}`) along with add (`[data-ann-add]`) and remove (`[data-ann-remove]`) controls handled via delegated listeners in `ui_enhance.js`, and `/r/{id}` confirmation signing SHALL collect all non-empty `.tg-ann-row` entries into `payload.annotations`, validate that each non-empty row has a comment, and sign `sdd-harness/chat-confirmation/v2` over `SHA-256(JSON.stringify(payload.annotations))`.

#### Scenario: Отправка нескольких структурированных замечаний на /p/{id} и работа базовой строки без JS
- **GIVEN** открытая страница действия `/p/{id}` с `AllowComment=true` и авторизованный участник с cookie `sdd_session` и CSRF-токеном
- **WHEN** участник открывает `GET /p/{id}`, а затем отправляет `POST /p/{id}/respond` с двумя наборами полей `annotation_file_path`, `annotation_line_range`, `annotation_requirement_ref`, `annotation_comment` (а также отдельно проверяется отправка одной базовой строки без JS)
- **THEN** HTML на `/p/{id}` содержит контейнер `data-ann-rows`, базовую строку `.tg-ann-row` и кнопки `data-ann-add`/`data-ann-remove`, `POST /p/{id}/respond` сохраняет оба замечания в `ActionPageResponse.Annotations` с fail-closed проверкой сканера и отображает оба замечания в квитанции на `/p/{id}` и `/t/{id}`.

#### Scenario: Подписание решения на /r/{id} с несколькими структурированными замечаниями
- **GIVEN** ожидающее согласование `/r/{id}?snapshot=<sha>` с `CanSign=true`
- **WHEN** принимающий открывает `GET /r/{id}?snapshot=<sha>`
- **THEN** блок `#ann-box` содержит контейнер `data-ann-rows`, базовую строку `.tg-ann-row` с полями `data-ann-field="file_path|line_range|requirement_ref|comment"` и кнопки `data-ann-add`/`data-ann-remove`, а скрипт подписания собирает все непустые `.tg-ann-row` в массив `payload.annotations`, отклоняет строку без текста комментария до отправки и вычисляет подпись `sdd-harness/chat-confirmation/v2` по полному массиву `payload.annotations`.

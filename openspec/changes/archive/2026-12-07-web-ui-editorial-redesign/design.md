# Design: web-ui-editorial-redesign

## Architecture

Обновление затрагивает исключительно SSR-слой представления `internal/api` и встроенные через `//go:embed` шаблоны/ресурсы `internal/api/templates/`, не меняя схему БД, REST API и семантику протокола `recovery.v1`.

### 1. Визуальная дизайн-система и оболочка навигации (`styles.css`, `page_templates.go`)

- **Палитра и поверхности (Editorial / Notion):**
  - Светлая тема (по умолчанию при светлой системе): теплый холст `--bg: #fbfbfa`, приподнятые карточки `--card: #ffffff`, мягкая поверхность `--surface: #f4f3ef`, приглушенный текст `--muted: #6f6d66`, основной текст `--text: #2c2b28`, тонкие hairline-границы `--border: rgba(55, 53, 47, 0.11)`, мягкая тень карточки `--shadow-sm`, спокойный акцент `--accent: #2563eb` и семантические оттенки (`ok`, `warn`, `danger`, `info`).
  - Темная тема (по `prefers-color-scheme: dark` и явному выбору `[data-theme="dark"]`): теплый графит `--bg: #191918`, карточка `--card: #21211f`, поверхность `--surface: #2a2a27`, текст `--text: #ecebe6`, приглушенный `--muted: #9b9991`, границы `--border: rgba(255, 255, 255, 0.09)`.
  - Явный переключатель темы выставляет атрибут `data-theme="light|dark"` на `<html>` (ранний inline-инициализатор в `<head>` предотвращает вспышку темы при загрузке; отсутствие атрибута следует системной теме `prefers-color-scheme`).
- **Липкая верхняя навигация (`.tg-topnav`):**
  - Единая функция шаблона `topNav` расширена опциональной поддержкой контекста шапки `navShell` (`NavCounts{InboxOpen, ProposalsPending, ActiveAgents}`, `ActorName`, `ActorID`, `StreamEpoch`, `StreamCursor`), при этом `topNav` сохраняет совместимую разметку `.tg-topnav` и точные тексты ссылок `>Входящие</a>`, `>Задачи</a>`, `>Предложения</a>`, `>Спецификации</a>`.
  - Счетчики передаются через `data-count="N"` на `<a>` (когда `N > 0`) и отображаются через CSS `::after { content: attr(data-count); }`, сохраняя точную структуру HTML-текста ссылок.
  - Правая группа шапки содержит кнопку открытия палитры команд (`Cmd/Ctrl+K`) и кнопку меню профиля/темы с нативным HTML `popovertarget="tg-prefs-popover"` (без сторонних библиотек; при отключенном JS меню и переходы остаются неблокирующими).
- **MPA-переходы и CSS-состояния:**
  - `@view-transition { navigation: auto; }` для плавных нативных переходов между страницами в современных браузерах.
  - `:has(input:checked)` для карточек выбора `.tg-option` на `/p/{id}` и тактильный `:focus-visible`.
  - Статус-точки (`.tg-dot`, `.tg-dot-pulse` для активных агентов) и компактная типографика метаданных вместо 6-7 рамочных `.tg-pill` подряд.

### 2. Серверный Markdown, подсветка синтаксиса и оглавление (`markdown_render.go`)

- **Подсветка кода (`alecthomas/chroma/v2`):**
  - Модуль `github.com/alecthomas/chroma/v2` уже присутствует в `go.mod` (продвигаем в direct require).
  - Кастомный `goldmark` рендерер узла `ast.KindFencedCodeBlock` с приоритетом выше стандартного рендерера:
    - Извлекает язык из `node.Language(source)` и сырой текст блока кода.
    - Подбирает лексер `lexers.Get(lang)` (только по явно указанному языку; без эвристического `Analyse` на неизвестных блоках, чтобы избегать ложной раскраски и лишнего CPU).
    - При наличии лексера рендерит токены через `chromahtml.New(chromahtml.WithClasses(true), chromahtml.PreventSurroundingPre(true))` с CSS-классами `.chroma .k`, `.chroma .s`, `.chroma .c` и т. д. (стили в `styles.css` адаптированы под светлую и темную темы).
    - При неизвестном языке или ошибке токенизации выполняет безопасное `html.EscapeString` без сбоев.
    - Оборачивает блок в `<div class="tg-codeblock">` с компактной шапкой (название языка + кнопка `<button type="button" class="tg-copy-btn" data-copy-code>Копировать</button>`).
    - Raw HTML в Markdown остается запрещенным (default safe mode `goldmark`, без `html.WithUnsafe()`).
- **Оглавление (TOC) и якорные ссылки (`renderEditorialMarkdown`):**
  - Функция `renderEditorialMarkdown(src string) (template.HTML, []tocHeadingView, error)` проходит AST, собирает только заголовки уровня `2` и `3` (`<h2>`, `<h3>`), назначает им детерминированные уникальные `id="sec-<slug>-<n>"` (не трогая `<h1>`, чтобы не нарушать тест `<h1>Different Heading</h1>` и дедупликацию заглавного H1).
  - Узлы таблиц GFM оборачиваются (или стилизуются) в прокручиваемый контейнер `.tg-table-wrap`, чтобы широкие таблицы не ломали 2-колоночную сетку.

### 3. Адаптивные макеты страниц

- **Обзорные страницы (`/inbox`, `/tasks`, `/proposals`, `/specs`):**
  - Контейнер `.tg-shell` (`max-width: 1080px`), выразительная editorial-шапка страницы, компактная полоса `"Активные агенты"` (сохраняет все ACL-проверенные ссылки `/p/{id}`, `/t/{id}` и CSRF-форму `/leases/release`), чистые карточки с левой статус-точкой, ключевым типом и выровненными метаданными.
- **Страницы чтения и решений (`/s/{slug}`, `/t/{id}`, `/p/{id}`, `/r/{id}`):**
  - 2-колоночная сетка `.tg-split` (`minmax(0, 740px) minmax(220px, 280px)` на экранах `>= 1040px`, 1 колонка ниже).
  - Правый липкий сайдбар `.tg-aside`:
    - на `/s/{slug}`: оглавление (TOC при `>= 2` заголовках), статус, ревизия, утвердивший, кнопка копирования SHA-256;
    - на `/p/{id}`: статус запроса, быстрый якорь к форме выбора `#decision-section`, метаданные автора/адресата/задачи, оглавление (при `>= 2` заголовках) и краткий список источников;
    - на `/t/{id}`: сводка задачи (статус, версия, участники, количество документов и реплик), быстрые ссылки к форме ответа `#reply-form` и согласованию `/r/{id}`;
    - на `/r/{id}`: статус согласования, ревизия, принимающий, быстрый переход к `#sign-section` и SHA снимка с копированием.

### 4. Progressive Enhancement (`internal/api/templates/ui_enhance.js`)

- Встраивается через `//go:embed` и подключается внизу авторизованных страниц (`{{uiScript}}`), строго укладываясь в существующий `actionPageCSP` (`script-src 'unsafe-inline'; connect-src 'self'`).
- **Live SSE-уведомления:**
  - Авторизованные страницы передают на `<main>` атрибуты `data-stream-epoch` и `data-stream-cursor` (из `ReliabilityStore.GetStreamState`, если хранилище реализует интерфейс).
  - Скрипт открывает потоковый `fetch('/api/v1/events', { headers: { 'Recovery-Version': 'recovery.v1', 'Stream-Epoch': epoch, 'Last-Event-ID': cursor }, credentials: 'same-origin', signal })`, читает фреймы SSE построчно и при приходе события с `id > cursor` (события уже отфильтрованы сервером по ACL и не содержат сырых комментариев) обновляет курсор и показывает ненавязчивый баннер вверху/внизу экрана: `«Появились новые события · Обновить»` с кнопкой перезагрузки и кнопкой скрытия.
  - При `409 stream_reset` / обрыве сети используется ограниченный экспоненциальный backoff (до 30s) и корректная отмена через `AbortController` на `pagehide`. Никаких токенов в `localStorage`/`sessionStorage`.
- **Клавиатурная навигация и палитра команд `<dialog>`:**
  - Игнорирует одиночные клавиши, когда фокус находится внутри `input`, `textarea`, `select` или `contenteditable`.
  - Поддерживает `j`/`k` (подсветка и прокрутка `.tg-mail-item`), `Enter` (переход по основной ссылке выделенного элемента), `/` (фокус в поле поиска), `g` + `i`/`t`/`p`/`s` (переход в раздел), `Cmd/Ctrl+Enter` (отправка формы из `<textarea>`), `Cmd/Ctrl+K` (открытие `<dialog id="tg-cmdk">`), `?` (переключение шпаргалки клавиш).
  - Палитра `<dialog id="tg-cmdk">` (без тега `<form>`, чтобы не нарушать инвариант отсутствия `<form>` на отвеченных страницах `/p/{id}`) фильтрует стандартные разделы и видимые ссылки текущей страницы (уже отрендеренные сервером с учетом ACL -- никакой утечки скрытых данных). Страница входа `login.html` не подключает `themeBootScript`/`ui_enhance.js` и не содержит ссылок на `localStorage`.
  - Кнопки `[data-copy-code]` и `[data-copy-text]` копируют код/SHA через `navigator.clipboard.writeText` с краткой индикацией `Скопировано`.

## Code Map

- `internal/api/markdown_render.go` (новый) -- безопасный `goldmark` + `chroma/v2` рендерер fenced-кода, извлечение TOC (`h2`/`h3`), обертка таблиц, helper `renderEditorialMarkdown`.
- `internal/api/templates/styles.css` (изменение) -- полная editorial/Notion дизайн-система, светлая/темная палитра, токены подсветки `.chroma`, 2-колоночный `.tg-split`, липкая шапка `.tg-topnav` со счетчиками `data-count`, статус-точки, MPA `@view-transition`, `:has(:checked)`, стили `<dialog>` и `popover`.
- `internal/api/templates/ui_enhance.js` (новый) -- компактный vanilla JS для переключателя темы, копирования кода/SHA, клавиатурных шорткатов, палитры `<dialog id="tg-cmdk">` и потокового SSE-баннера по `recovery.v1`.
- `internal/api/page_templates.go` (изменение) -- embed `ui_enhance.js`, функции `themeBootScript`, `uiScript`, `topNavWithShell`, view-модели `navShellView` и `tocHeadingView`, вычисление ACL-безопасных счетчиков навигации и SSE-курсора.
- `internal/api/inbox_page.go` (изменение) -- передача `navShellView` (счетчики + SSE cursor) и TOC/сводки в `/inbox`, `/tasks`, `/specs`, `/s/{slug}`, `/t/{id}`.
- `internal/api/action_pages.go`, `internal/api/decision_actions.go`, `internal/api/review_page.go` (изменение) -- передача `navShellView` и TOC/метаданных в `/p/{id}`, `/proposals`, `/r/{id}` (без изменения логики ACL, CSRF, SHA и Ed25519).
- `internal/api/templates/inbox.html`, `tasks.html`, `proposals.html`, `specs.html`, `spec_detail.html`, `thread.html`, `action_page.html`, `review_page.html`, `login.html` (изменение) -- применение обновленной editorial-верстки, 2-колоночных страниц чтения, компактной панели активных агентов, палитры команд и progressive enhancement.
- `internal/api/events_page.go` (новый) -- обработчик `GET /events` (аутентификация до чтения БД, загрузка последних событий через `ListEventsSince`, ACL-фильтрация через `canActorSeeEvent`, фильтрация по категориям и `q`, deep-links на `/p/{id}`, `/t/{id}`, `/s/{slug}`, `/proposals`, `/tasks`).
- `internal/api/templates/events.html` (новый) -- editorial SSR-шаблон ленты событий с вкладками категорий, поиском и карточками событий.
- `internal/api/editorial_ui_test.go` (новый) -- автоматизированные тесты на все новые сценарии OpenSpec (подсветка кода + XSS-экранирование, TOC `h2`/`h3` без порчи `h1`, 2-колоночный layout, ACL-счетчики шапки, SSE-курсор и отсутствие утечек, страница `/events` с ACL и auth-gate, сохранение `actionPageCSP` и `Cache-Control`).
- `go.mod` (изменение через `go mod tidy`) -- перевод уже присутствующего `github.com/alecthomas/chroma/v2` из `indirect` в `direct`.

## Spec Change Log

- **2026-12-07 (Review Pass 1 -- `bad_spec`):**
  - **Триггер:** Blind Hunter #1 (постоянный SSE на каждой вкладке истощает `pgxpool` и лимит 6 соединений HTTP/1.1) и #2 (`buildNavShell` дублировал запросы на `/inbox` и `/proposals` и грузил все статусы предложений).
  - **Изменено в `design.md`:** клиент `ui_enhance.js` координирует вкладки через `navigator.locks` + `BroadcastChannel("sdd-sse-v1")` (не более 1 SSE-потока на браузер), ставит поток на паузу при `document.visibilityState === "hidden"` и закрывает поток сразу после показа баннера обновления (с возобновлением на `pageshow`/`visibilitychange`); `buildNavShell` фильтрует `ListProposals` по `pending`/`publishing` и переиспользует уже загруженные выборки на `/inbox` и `/proposals`; на `/t/{id}` добавлено оглавление `.tg-toc` с единым `seenIDs` на страницу.
  - **Избегаемое плохое состояние:** исчерпание пула PostgreSQL при 3-4 открытых вкладках и подвисание HTTP/1.1 в браузере; двойные запросы на каждом рендере `/inbox` и `/proposals`.
  - **KEEP:** сохранить 100% чистый Go SSR (`embed.FS`), точный `actionPageCSP`, отсутствие `<form>` на отвеченных `/p/{id}`, отсутствие `localStorage` на `login.html`, `fetch('/api/v1/events')` с `Recovery-Version: recovery.v1` и cookie `sdd_session`, серверную подсветку `chroma/v2` и безопасное экранирование raw HTML.
- **2026-12-07 (Запрос пользователя -- Контрактная правка `/events`):**
  - **Триггер:** запрос пользователя на отдельную страницу с лентой событий (`GET /events`) и улучшенный просмотр обновлений.
  - **Изменено в `proposal.md`, `design.md`, `tasks.md`, `specs/action-pages/spec.md`:** добавлен чистый Go SSR-маршрут `GET /events` с пунктом навигации `События`, фильтрацией категорий, поиском и ACL через `canActorSeeEvent`; SSE-баннер отфильтровывает фоновые служебные события и показывает тип реального события со ссылкой «Открыть».
  - **Избегаемое плохое состояние:** спам баннером «Появились новые обновления» на фоновые heartbeat-события без возможности посмотреть сами события.
  - **KEEP:** строгий auth-gate до чтения БД, ACL через `canActorSeeEvent`, metadata-only события без сырых комментариев/PII, сохранение всех существующих маршрутов и `actionPageCSP`.

## Review Triage Log

- **2026-12-07 (Pass 1 -- Blind Hunter + Edge Case Hunter + UI Screenshot):** `intent_gap=0`, `bad_spec=2` (`high=1, medium=1`), `patch=5` (`medium=3, low=2`), `defer=1` (`medium=1`: `internal/store/postgres.go:638-670` -- shared LISTEN fan-out broker in `PGStore`), `reject=0`. `addressed_findings`: SSE single-leader + visibility pause + close-on-notify; `buildNavShell` query deduplication + status filtering; `markdown_render.go` collision-free IDs / rune-cap / entity decode / 64KB cap / `/t/{id}` TOC; `ui_enhance.js` shortcuts/IME/confirm-mode/copy-fallback/bfcache; `styles.css` & detail templates visual polish (inline SHA+copy, scrollable aside, `h2/h3/h4` hierarchy, Notion inline `code`).

## Verification Strategy

1. **Автоматические тесты новых сценариев (`internal/api/editorial_ui_test.go`):**
   - Подсветка кода (`chroma/v2`) для известных языков (`go`, `sql`, `bash`), безопасный fallback для неизвестного языка и fail-closed экранирование `<script>` внутри Markdown и внутри code-блоков.
   - Генерация TOC только по `h2`/`h3` с детерминированными `id`, при этом совпадающий начальный `h1` дедуплицируется как прежде, а отличный `h1` сохраняется как `<h1>...</h1>`.
   - Рендер 2-колоночного layout (`.tg-split`, `.tg-aside`) на `/s/{slug}`, `/p/{id}`, `/t/{id}`, `/r/{id}` и сохранение всех обязательных элементов на `/inbox`, `/tasks`, `/proposals`, `/specs`.
   - Проверка ACL на счетчиках шапки (`data-count`): чужие `restricted` страницы не увеличивают счетчик `dev-2`.
   - Проверка передачи `data-stream-epoch` / `data-stream-cursor` только авторизованным страницам (и отсутствие на странице входа `login.html`), сохранение точного `actionPageCSP` и `Cache-Control: no-store`, отсутствие внешних URL (`http://`, `https://`) в шаблонах и CSS.
2. **Полная регрессия репозитория:**
   - `ctx agent check --dir <wt>` (`go vet ./...`, `go test ./...`) и `go test -race ./...`.
   - `ctx agent spec validate --dir <wt> --change web-ui-editorial-redesign`.
   - Аудит стека: проверка, что `cmd/harness-hook` по-прежнему зависит только от stdlib и в репозитории нет файлов Node.js/Bun/TypeScript/Python.

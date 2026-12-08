# Capability Delta: action-pages

## ADDED Requirements

### Requirement: Закрепленная панель действий (Sticky Action Dock) на `/p/{id}`, `/r/{id}` и `/review/{id}`
When an authenticated user opens `GET /p/{id}`, `GET /r/{id}`, or `GET /review/{id}`, `control-plane` SHALL render a pure-Go SSR sticky action dock (`.tg-action-dock`) within the page without external runtimes or weakening `Content-Security-Policy` (`actionPageCSP`) and `Cache-Control: no-store`, displaying the current decision status (and gate level badge on `/p/{id}` when set), a structured annotations counter (`data-dock-ann-count`) reflecting recorded annotations on terminal receipts or live non-empty `.tg-ann-row` entries during editing, and a direct anchor action to `#decision-section` on open `/p/{id}` or `#sign-section` on signable `/r/{id}` and `/review/{id}` so the reviewer can jump to the choice or signature controls without scrolling through a long document.

#### Scenario: Закрепленная панель действий на открытых `/p/{id}` и `/r/{id}` (и `/review/{id}`)
- **GIVEN** открытая страница действия `/p/{id}` с длинным описанием и уровнем `L2`, а также командная задача с ожидающим согласованием `/r/{task_id}?snapshot=<sha>` (и алиасом `/review/{task_id}?snapshot=<sha>`), доступные авторизованному по cookie `sdd_session` пользователю
- **WHEN** пользователь открывает `GET /p/{id}`, `GET /r/{task_id}?snapshot=<sha>` и `GET /review/{task_id}?snapshot=<sha>`
- **THEN** сервер отвечает `200 OK` с `Cache-Control: no-store` и строгим `Content-Security-Policy`, HTML каждой страницы содержит `.tg-action-dock` с текущим статусом, счетчиком замечаний `data-dock-ann-count` и якорной ссылкой на `#decision-section` (для `/p/{id}`) или `#sign-section` (для `/r/{task_id}` и `/review/{task_id}`), а на квитанции с записанными замечаниями счетчик отображает их фактическое число.

### Requirement: Очередь решений "Следующий запрос (N) ->" и "Пропустить" на `/p/{id}`, `/r/{id}` и `/review/{id}` с соблюдением ACL
When an authenticated non-viewer user opens `GET /p/{id}`, `GET /r/{id}`, or `GET /review/{id}`, `control-plane` SHALL compute the remaining open actionable items in the user's `mine` queue (open `action_page` items the actor is permitted to answer and pending `review` items, excluding the current item) strictly enforcing `team` and `restricted` audience ACL before computing both the next URL and remaining count `N`, SHALL preserve a validated `return_to` path across `/p/{id}`, `/r/{id}`, and `/review/{id}`, SHALL render a "Следующий запрос (N) ->" action on answered/closed receipts (including post-signature `#sign-receipt` on `/r/{id}` and `/review/{id}`) when `N > 0`, and SHALL render a non-mutating "Пропустить" link to the next open item on open pages when `N > 0`.

#### Scenario: Переход к следующему запросу на квитанции ответа и кнопка "Пропустить" на открытой странице
- **GIVEN** в очереди `mine` пользователя `admin-1` есть 2 открытые командные страницы действия `P1` и `P2` и 1 ожидающее согласование `R1`, при этом пользователь открыл `P1` из `/inbox?scope=mine` с параметром `return_to`
- **WHEN** `admin-1` открывает открытую `GET /p/P1?return_to=%2Finbox%3Fscope%3Dmine`, затем фиксирует ответ через `POST /p/P1/respond` и открывает квитанцию `GET /p/P1?return_to=%2Finbox%3Fscope%3Dmine`, а также открывает квитанцию записанного решения `GET /review/{R1}?snapshot=<sha>`
- **THEN** на открытой странице `P1` отображается кнопка "Пропустить" со ссылкой на следующий открытый элемент очереди (с сохраненным `return_to`) без изменения статуса `P1`, на квитанции отвеченной `P1` отображается кнопка "Следующий запрос (2) ->" со ссылкой на следующий открытый элемент, а на странице согласования `/r/{R1}` и `/review/{R1}` переданы безопасные метаданные следующего запроса очереди для отображения в квитанции и `.tg-action-dock`.

#### Scenario: Строгая ACL-фильтрация очереди решений без утечки чужих restricted-записей
- **GIVEN** в `control-plane` есть открытая командная страница `P_open` (видимая `dev-2`), уже отвеченная командная страница `P_done` и 2 открытые `restricted`-страницы, адресованные `dev-1` и недоступные `dev-2`
- **WHEN** `dev-2` открывает квитанцию `GET /p/P_done` и открытую страницу `GET /p/P_open`
- **THEN** на `P_done` счетчик оставшихся запросов равен `1` и ссылка ведет только на `P_open`, а на `P_open` очередь оставшихся запросов пуста (`N == 0`, кнопки "Пропустить" и "Следующий запрос" не ссылаются на скрытые `restricted`-страницы и не раскрывают их количество).

### Requirement: Структурные вкладки документов OpenSpec на `/p/{id}` с режимом "Показать все целиком"
When an authenticated user opens `GET /p/{id}` whose `BodyMarkdown` contains two or more top-level OpenSpec document sections (such as `## Документ: <path>`, `## Сводка изменений и верификации`, `## Proposal`, `## Design`, `## Tasks`, `## Spec`, or `## <Title>` headings separated by `---` outside fenced code blocks), `control-plane` SHALL render those sections in pure-Go SSR as accessible tab panels (`.tg-doc-tabs` / `.tg-doc-panel`) with safe HTML-escaped Markdown, unique heading IDs synchronized with the page TOC, and an explicit "Показать все целиком" mode toggle while keeping `page.BodyMarkdown` and `content_sha256` immutable, keeping all panels visible in the initial HTML for progressive enhancement without JS, and enabling client-side tab switching without page reload when JS is available.

#### Scenario: Многодокументный чекпоинт OpenSpec рендерится со структурными вкладками и режимом "Показать все целиком"
- **GIVEN** страница действия `/p/{id}`, тело которой содержит чекпоинт с секциями `## Документ: proposal.md` (с сырым тегом `<script>alert(1)</script>`), `## Документ: design.md` (с блоком кода ```` ```md\n---\n## Fake Heading\n``` ````) и `## Документ: tasks.md`
- **WHEN** авторизованный пользователь открывает `GET /p/{id}`
- **THEN** сервер рендерит панель вкладок `.tg-doc-tabs` ровно для трех документов (`Proposal`, `Design`, `Tasks`) и кнопку режима "Показать все целиком", не разбивает документ по `## Fake Heading` внутри блока кода, экранирует `<script>`, сохраняет все три панели `.tg-doc-panel` в исходном SSR HTML с уникальными якорями TOC и не изменяет `content_sha256` страницы.

#### Scenario: Однодокументная страница действия рендерится без лишней панели вкладок
- **GIVEN** обычная страница действия `/p/{id}` с коротким вопросом без разделителей документов и без двух и более структурных секций OpenSpec
- **WHEN** авторизованный пользователь открывает `GET /p/{id}`
- **THEN** страница рендерит единый блок `.tg-body` без панели `.tg-doc-tabs`, сохраняя стандартный редакционный вид и `.tg-action-dock`.

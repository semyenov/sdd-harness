# Capability: action-pages

## ADDED Requirements

### Requirement: Серверный эндпоинт глобального поиска `GET /api/v1/ui/search` с соблюдением ACL и приоритетным `next_inbox_item`
When an authenticated user requests `GET /api/v1/ui/search` (via `sdd_session` cookie, Bearer token, or `X-Workspace-Token`), `control-plane` SHALL enforce authentication strictly before querying storage, set `Cache-Control: no-store`, enforce audience ACL (`team` vs `restricted`) inside the store query layer for `action_pages` and `buildUnifiedInbox`, exclude `revoked` or non-`confirmed`/`team` materials when matching `specs`, return compact grouped matches (`pages`, `tasks`, `specs`, `proposals`) with relative SSR links (`/p/{id}`, `/t/{id}`, `/s/{slug}`, `/proposals`) without dumping raw Markdown bodies, and include the highest-priority ACL-visible `next_inbox_item` (`L3 -> L2 -> L1`) from the viewer's `mine` inbox.

#### Scenario: Глобальный поиск по cookie `sdd_session` возвращает сгруппированные результаты и не раскрывает `restricted` и `revoked` данные
- **GIVEN** в `control-plane` созданы: командная задача `T1` (`SDD-101`, `"Поиск в палитре"`), открытая командная страница `P_team` (`"Палитра: подтвердить макет"`), открытая `restricted`-страница `P_restr` (`"Секретный токен палитры"`, адресована `admin-1` и недоступна `dev-2`), утвержденная спецификация `S1` (`slug: "cmdk-search"`) с активным материалом, спецификация `S_revoked` со ссылкой на отозванный (`revoked`) материал со словом `"палитра"`, и предложение `PR1` (`"Решение по палитре"`)
- **WHEN** неавторизованный клиент, затем `admin-1` и `dev-2` (с валидной cookie `sdd_session`) вызывают `GET /api/v1/ui/search?q=палитр`
- **THEN** неавторизованный запрос отклоняется с `401 Unauthorized` без обращения к данным, ответы `admin-1` и `dev-2` возвращают `200 OK` с заголовком `Cache-Control: no-store` и сгруппированными категориями (`pages`, `tasks`, `specs`, `proposals`), `admin-1` видит `P_team` и `P_restr`, `dev-2` видит `P_team`, `T1`, `PR1`, но НЕ видит чужую `restricted`-страницу `P_restr`, и ни один участник не получает совпадение по отозванному материалу `S_revoked`.

#### Scenario: Приоритетный `next_inbox_item` учитывает гейты `L3 -> L2 -> L1` и audience ACL
- **GIVEN** в `control-plane` открыты командная `L1`-страница `P_l1` (создана позже) и `restricted` `L3`-страница `P_l3_restr`, адресованная только `admin-1` (недоступная `dev-2`)
- **WHEN** `admin-1` и `dev-2` вызывают `GET /api/v1/ui/search` (с пустым `q`)
- **THEN** `admin-1` получает `next_inbox_item` со ссылкой `/p/<P_l3_restr>` (приоритет `L3`), а `dev-2` получает `next_inbox_item` со ссылкой `/p/<P_l1>` без раскрытия существования `P_l3_restr`, при этом `groups` в обоих ответах пуст.

### Requirement: Глобальный поиск, маршрут `/team` (`g m`), группировка категорий и быстрые команды в `<dialog id="tg-cmdk">`
When an authenticated user opens `<dialog id="tg-cmdk">` on any Go SSR page, `control-plane` SHALL include `/team` (`"Команда"`, shortcut `g m`) in the palette navigation and keyboard handler (and document `m` in `.tg-cmdk-foot`), SHALL provide quick commands for switching theme (`Авто`, `Светлая`, `Темная`) and jumping to the next open inbox request (`next_inbox_item` with fallback to `/inbox`), SHALL execute debounced same-origin `GET /api/v1/ui/search` requests while typing and cancel superseded or closed-dialog requests via `AbortController`, SHALL render results grouped by category (`.tg-cmdk-group`) strictly via safe DOM APIs (`createElement` and `textContent` without `innerHTML`, validating relative `href` paths) with keyboard navigation (`ArrowDown`/`ArrowUp`/`Enter`) across both links (`a.tg-cmdk-item`) and action buttons (`button.tg-cmdk-item`), and SHALL preserve full no-JS SSR functionality and existing `Content-Security-Policy` without storing auth tokens in `localStorage` or `sessionStorage`.

#### Scenario: Палитра `Cmd+K` поддерживает `/team` (`g m`), быстрые команды, дебаунс с `AbortController` и безопасный рендеринг без `innerHTML`
- **GIVEN** авторизованный пользователь открыл любую Go SSR страницу (например `/inbox`, `/tasks` или `/specs`)
- **WHEN** сервер рендерит HTML и отдает встроенные ассеты `ui_enhance.js` и `styles.css`
- **THEN** подвал `.tg-cmdk-foot` содержит подсказку `g i/t/p/s/e/m`, `ui_enhance.js` содержит маршрут `/team` и обработчик `g m`, быстрые команды переключения темы (`applyTheme`) и перехода к следующему открытому запросу во входящих, дебаунс-вызов `/api/v1/ui/search` с `AbortController`, группировку по категориям `.tg-cmdk-group`, поддержку `button.tg-cmdk-item` в клавиатурной навигации и НЕ использует `innerHTML` в коде палитры, а `styles.css` определяет стили для `.tg-cmdk-group`, `button.tg-cmdk-item` и `.tg-cmdk-status`.

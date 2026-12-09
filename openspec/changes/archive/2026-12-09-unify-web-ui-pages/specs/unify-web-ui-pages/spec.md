# Spec Delta: unify-web-ui-pages

## ADDED Requirements

### Requirement: Единая структура шапок, заголовков и навигации Web UI
All rendered Web UI pages MUST use a consistent `<title>` format (`... — CTX`) and `<header class="tg-page-head">` structure. List pages (`/inbox`, `/tasks`, `/proposals`, `/specs`, `/events`, `/team`, `/agents`, `/architecture`) MUST include a `tg-kicker` status indicator inside `<header class="tg-page-head">`. Detail pages (`/p/{id}`, `/r/{id}`, `/t/{id}`, `/s/{slug}`) MUST wrap their title and back-link in `<header class="tg-page-head tg-detail-head">`. Checkpoint and review pages (`/p/{id}`, `/r/{id}`) MUST highlight `inbox` as the active `TopNav` item and label their back-link `Входящие`.

#### Scenario: Списковые страницы имеют единый header и kicker
- GIVEN пользователь открывает любую списковую страницу (`/inbox`, `/tasks`, `/proposals`, `/specs`, `/events`, `/team`, `/agents`, `/architecture`)
- WHEN сервер рендерит HTML-страницу
- THEN `<title>` заканчивается на `— CTX`, а внутри `<header class="tg-page-head">` присутствует `div.tg-kicker` со статус-точкой `tg-status-inline accent`

#### Scenario: Детальные страницы имеют единый header, title и навигацию
- GIVEN пользователь открывает детальную страницу `/p/{id}`, `/r/{id}`, `/t/{id}` или `/s/{slug}`
- WHEN сервер рендерит HTML-страницу
- THEN `<title>` заканчивается на `— CTX`, шапка обернута в `<header class="tg-page-head tg-detail-head">`, а для `/p/{id}` и `/r/{id}` в `TopNav` активен пункт «Входящие» и ссылка возврата ведет во «Входящие»

### Requirement: Единые фильтры, табы, пустые состояния и семантика баннеров
All list and detail pages MUST use consistent interactive controls and status semantics: search reset links MUST be labeled `Сбросить`, empty states MUST use `div.tg-banner.neutral` (with `hx-boost="true"` for reset/action links inside HTMX regions), error banners MUST use `tg-banner error` (not `tg-banner danger`), tab counters MUST use `<span class="tg-tab-count">`, action arrows MUST use `&rarr;` instead of ASCII `->`, and `/architecture` tabs MUST perform targeted HTMX swaps on `#architecture-region`.

#### Scenario: Единые пустые состояния, сброс поиска, табы и баннеры ошибок
- GIVEN сервер рендерит страницы `/inbox`, `/proposals`, `/specs`, `/events`, `/architecture`, `/team`, `/agents`, `/t/{id}`, `/p/{id}` и `/r/{id}`
- WHEN отображаются фильтры, табы, пустые состояния или баннеры ошибок
- THEN кнопки сброса поиска имеют текст `Сбросить`, пустые состояния в `review_page.html` используют `tg-banner neutral`, табы `thread.html` используют `tg-tab-count`, `architecture.html` использует `#architecture-region` для HTMX-переключения, в шаблонах нет `tg-banner danger` и ASCII `->` в ссылках действий

### Requirement: Единое отображение времени и отсутствие инлайн-стилей
All list pages displaying timestamps (`/inbox`, `/tasks`, `/proposals`, `/specs`, `/events`) MUST render timestamps using `<time class="tg-card-time" data-utc="...">` so `ui_enhance.js` formats them consistently. Detail page templates (`action_page.html`, `review_page.html`, `spec_detail.html`, `thread.html`) MUST NOT contain inline `style="..."` attributes and MUST use CSS classes defined in `styles.css`.

#### Scenario: Время на списках использует time[data-utc], а детальные шаблоны не содержат inline style
- GIVEN сервер рендерит списковые и детальные страницы Web UI
- WHEN проверяется HTML-разметка шаблонов
- THEN карточки списков содержат `<time class="tg-card-time" data-utc="...">`, а в `action_page.html`, `review_page.html`, `spec_detail.html` и `thread.html` отсутствуют инлайн-атрибуты `style="..."`

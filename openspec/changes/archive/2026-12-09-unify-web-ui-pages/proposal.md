# Proposal: Унификация всех страниц Web UI (`unify-web-ui-pages`)

## Why

В ходе аудита всех 14 страниц Go SSR Web UI (`internal/api/templates/*.html` и `internal/api/views/*.templ`) выявлены визуальные и структурные расхождения между списковыми и детальными страницами:
- часть списковых страниц не имеет `tg-kicker` в `<header class="tg-page-head">`, а детальные страницы (`/p/{id}`, `/r/{id}`, `/t/{id}`) обходятся без `<header>`-обертки или используют отдельный класс (`tg-spec-head`);
- в `<title>` страниц `/r/{id}` и `/s/{slug}` отсутствует суффикс `— CTX`, а в `action_page.html` и `review_page.html` ссылка возврата называется `Почта` вместо `Входящие` при пустом активном пункте в `TopNav`;
- различаются тексты сброса поиска (`Очистить поиск` vs `Сбросить` vs `Сбросить поиск`), формат счетчиков в табах (`(N)` vs `tg-tab-count`), пустые состояния (`<p style="...">` vs `tg-banner neutral`), стрелки (`->` vs `&rarr;`) и классы error-баннеров (`tg-banner danger` vs `tg-banner error`);
- детальные шаблоны (`action_page.html`, `review_page.html`, `spec_detail.html`, `thread.html`) содержат десятки инлайн `style="..."`, а локализацию времени `<time class="tg-card-time" data-utc="...">` из `ui_enhance.js` использует только `views/tasks.templ`;
- на `/architecture` табы делают полный swap `<body>` вместо таргетного `#architecture-region`.

Приведение всех страниц к единому визуальному и структурному стандарту делает интерфейс предсказуемым, снижает визуальный шум и упрощает дальнейшее развитие UI.

## What Changes

1. **Шапки, `<title>` и навигация:**
   - Добавить `tg-kicker` со статус-точкой `tg-status-inline accent` на списковые страницы `proposals.html`, `specs.html`, `events.html`, `architecture.html` (единообразно с `inbox.html`, `team.html`, `agents.templ`, `tasks.templ`).
   - Обернуть шапки детальных страниц `action_page.html`, `review_page.html`, `thread.html`, `spec_detail.html` в единый `<header class="tg-page-head">` (сохранив компактность split-layout).
   - Унифицировать `<title>` на `review_page.html` (`{{.Title}} — Согласование — CTX`) и `spec_detail.html` (`{{.Title}} — Спецификация — CTX`).
   - Заменить back-link `&larr; Почта` на `&larr; Входящие` в `action_page.html` и `review_page.html` и передавать `active="inbox"` в `topNavShell`.

2. **Фильтры, табы, пустые состояния и типографика:**
   - Унифицировать текст кнопки сброса поиска на `Сбросить` во всех списках (`inbox.html`, `proposals.html`, `specs.html`, `events.html`, `tasks.templ`) и добавить `hx-boost` к ссылкам в empty-state `inbox.html` и `events.html`.
   - Заменить текстовые счетчики `(N)` в табах `thread.html` на `<span class="tg-tab-count">N</span>`.
   - Заменить `<p style="...">` пустые состояния в `review_page.html` на `div.tg-banner.neutral`.
   - Заменить ASCII `->` на `&rarr;` в `action_page.html` и `review_page.html`.
   - Унифицировать класс баннеров ошибок на `tg-banner error` в `views/agents.templ` и `team.html`.

3. **Чистая верстка, `<time data-utc>` и HTMX:**
   - Заменить `<span class="tg-card-time">` на `<time class="tg-card-time" data-utc="..." title="...">` на списковых страницах (`inbox.html`, `proposals.html`, `specs.html`, `events.html`), где передается UTC timestamp, чтобы работал единый форматер `ui_enhance.js`.
   - Вынести инлайн `style="..."` из `action_page.html`, `review_page.html`, `spec_detail.html`, `thread.html` в переиспользуемые CSS-классы в `internal/api/templates/styles.css`.
   - Перевести табы `architecture.html` на таргетный HTMX swap `#architecture-region` (единообразно с остальными списками).

## Boundaries & Constraints

- **Always:**
  - Сохранять чистый Go SSR + HTMX + `styles.css` без добавления Node.js/TypeScript/Python.
  - Сохранять обратную совместимость всех существующих URL, POST-форм, CSRF-полей и HTMX-идентификаторов (`#inbox-region`, `#proposals-region`, `#specs-region`, `#events-region`, `#task-live-region`).
  - После правки `*.templ` перегенерировать `*_templ.go` (`templ generate`) и прогонять `make check`.
  - Сохранять поддержку светлой и темной тем (`styles.css` CSS-переменные) и адаптивность.
- **Ask First:**
  - Если потребуется изменить HTTP API контракты, маршруты или структуру JSON/store-моделей.
  - Если потребуется миграция `templates/*.html` на `views/*.templ`.
- **Never:**
  - Не менять бизнес-логику governance, approve/reject, CSRF-проверок и ACL.
  - Не удалять существующие `data-*` атрибуты, используемые `ui_enhance.js` или тестами.

## Non-Goals

- Миграция всех `internal/api/templates/*.html` на `templ` (отдельная архитектурная задача).
- Разбиение `styles.css` / `ui_enhance.js` на отдельные файлы.
- Добавление новых фич (группировка inbox, inline-approve в proposals, HITL-breadcrumbs).

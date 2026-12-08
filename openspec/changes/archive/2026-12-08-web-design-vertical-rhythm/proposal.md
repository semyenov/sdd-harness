# Proposal: web-design-vertical-rhythm

## Why

После последовательного развития Go SSR веб-интерфейса (`styles.css` и шаблоны списочных и детальных страниц) накопились визуальные и геометрические расхождения:
- Верхняя навигация `.tg-topnav` расширена до `1240px` (с полями `20px`), а основной контейнер `main.tg-shell` остался на `1080px` (с полями `24px`), из-за чего края шапки и контента не лежат на одной вертикальной оси.
- Вертикальные и блочные отступы используют разнородные магические значения (`9px`, `10px`, `14px`, `18px`, `22px`, `28px`, `34px`) вместо единой шкалы кратности `4px/8px`.
- Шапка списочных страниц (`.tg-page-head`) избыточно высока и дублирует имя/ID текущего участника `ActorName (ActorID)`, которые уже присутствуют в кнопке профиля `.tg-prefs-btn` и поповере `#tg-prefs-popover` верхней навигации; в `events.html` также сохранились отдельные inline-атрибуты `style="..."`.
- Контролы тулбара (`.tg-tabs`, `.tg-search-bar input.tg-input`, `.tg-btn-search`) имеют разную оптическую высоту, а вторичные чипы `.tg-chip` не зафиксированы по высоте.
- Hover карточек `.tg-mail-item:hover` использует тяжелую тень `--shadow-md`, а в `styles.css` присутствует дублирующееся правило `.tg-agent-actions`.
- На страницах чтения (`/p/{id}`, `/t/{id}`, `/s/{slug}`, `/r/{id}`, `/review/{id}`) смещения `html { scroll-padding-top }` и `.tg-aside { top }` не откалиброваны под однострочную высоту `.tg-topbar-wrap`, а нижний отступ страниц с `.tg-action-dock` требует явного запаса, чтобы закрепленный док не перекрывал `.tg-footer`.

## What Changes

- Выровнять горизонтальную сетку `main.tg-shell` с `.tg-topnav` по единой ширине `max-width: 1240px` и полям `20px`, сохранив комфортную ширину чтения текста в `.tg-split` (`grid-template-columns: minmax(0, 1fr) minmax(268px, 300px)`) и `max-width: 72ch` для прозы и подзаголовков.
- Ввести в `:root` единую шкалу отступов `4px/8px` (`--space-1`..`--space-8`) и перевести на нее отступы `main.tg-shell`, `.tg-page-head`, `.tg-filters-stack`, `.tg-mail-list`, `.tg-agents-cards`, `.tg-inbox-zone + .tg-inbox-zone`, `.tg-body` (`h2`, `h3`, `p`, `.tg-codeblock`) и `.tg-kv`.
- Уплотнить шапку списочных страниц `.tg-page-head` и `.tg-page-head h1.tg-title`, убрать дублирование `ActorName (ActorID)` из `.tg-kicker` на `/inbox`, `/tasks`, `/agents`, `/proposals`, `/specs`, `/events` и `/team` (с полным сохранением `#inbox-selection-kicker` и всех `hx-select-oob` якорей), а также убрать оставшиеся inline `style="..."` из `events.html`.
- Унифицировать оптическую высоту контролов тулбара до `36px` (`.tg-tabs`, `.tg-search-bar input.tg-input`, `.tg-btn.tg-btn-search`) и `28px` для `.tg-chip` с выравниванием `align-items: center`.
- Заменить тяжелый hover `.tg-mail-item:hover` на спокойный editorial-эффект (`border-color: var(--border-strong)` + `box-shadow: var(--shadow-sm)`) и удалить дублирующееся правило `.tg-agent-actions` в `styles.css`.
- Откалибровать вертикальный баланс страниц чтения: `.tg-aside { top: 68px; }`, `html { scroll-padding-top: 72px; }` и достаточный `padding-bottom` на страницах с `.tg-action-dock` (`main.tg-shell:has(.tg-action-dock)`), исключающий перекрытие `.tg-footer`.

## Boundaries & Constraints

- **Always:** Сохранять чистый Go SSR + pure CSS (`embed.FS`), строгий `Content-Security-Policy`, `Cache-Control: no-store`, отсутствие inline `style="..."`, внешних URL (`http://`, `https://`, `@import`) и `data:image/`, контракт однострочной навигации `.tg-topnav` (`max-width: 1240px`), все существующие ID и `hx-select-oob` якоря (включая `#inbox-selection-kicker`), а также no-JS fallback.
- **Ask First:** Любое изменение публичных маршрутов, API-контрактов, прав доступа (ACL) или структуры `.tg-topnav` требует отдельного согласования.
- **Never:** Не добавлять Node.js/TypeScript/CSS-препроцессоры, не ослаблять CSP, не удалять OOB-якоря и не ломать существующие автоматизированные тесты UI.

## Non-Goals

- Изменение цветовой палитры, тем оформления (light/dark) или бизнес-логики обработчиков Go.
- Перепроектирование однострочной верхней навигации `.tg-topnav` (контракт `1240px` и медиа-запросов сохраняется).
- Изменение JavaScript-логики в `ui_enhance.js` или поведения HTMX/SSE.

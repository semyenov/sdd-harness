---
owned_paths:
  - internal/api/templates/styles.css
  - internal/api/templates/thread.html
  - internal/api/templates/action_page.html
  - internal/api/templates/review_page.html
  - internal/api/templates/spec_detail.html
  - internal/api/templates/team.html
  - internal/api/editorial_ui_test.go
  - internal/api/compact_chrome_test.go
  - internal/api/detail_ui_polish_test.go
---
# Proposal: ui-compact-chrome-and-details

## Why

После унификации списковых карточек `.tg-ucard` остальные слои интерфейса CTX остаются визуально тяжелыми и неоднородными:

1. **Три уровня Header занимают ~220-260px до первой сущности:**
   - Верхний навбар `.tg-topnav` имеет высоту ~52px (`padding: 10px 20px`), кнопки `32-34px`.
   - Шапка страницы `.tg-page-head` занимает ~110px (`h1` до `32px`, `main.tg-shell` `padding-top: 20px`).
   - Пояса `.tg-ucard` (`10px 20px` head/foot, `16px 20px` body) можно уплотнить без потери читаемости.
2. **Фильтры, тулбары, поповеры и пустые состояния** не синхронизированы по высоте (`36px` против `28px`) и плотности.
3. **Детальные страницы (`/t/{id}`, `/p/{id}`, `/r/{id}`, `/s/{slug}`) и `/team` отстают от `.tg-ucard`:**
   - Боковые карточки `.tg-aside-card` имеют `border: 0` и визуально растворяются в фоне.
   - На `/t/{id}` полоса активного агента (`#task-active-agent`), карточки документов (`.tg-doc-card`) и реплики переписки (`.tg-msg`) используют старую плоскую разметку вместо четкого header / body / footer.
   - Вкладки OpenSpec (`.tg-doc-tabs`), форма выбора на `/p/{id}`/`/r/{id}` и таблица/форма на `/team` отличаются от общего языка `.tg-ucard` и `32px` контролов.

## What Changes

Выполняем обе волны синхронно (с параллельной реализацией стилей и детальных шаблонов):

- **Волна 1 — Компактные Header-ы, тулбары, поповеры и empty states:**
  - Сжимаем верхний навбар `.tg-topnav` до ~42-44px (`padding: 6px 20px`, `font-size: 13px`, действия `28px`, sticky `.tg-aside` `top: 56px`).
  - Делаем компактнее `.tg-page-head` (`h1.tg-title` `clamp(21px, 1.8vw, 24px)`, `margin-bottom: 12px`, 1-строчный `13px` подзаголовок, `main.tg-shell` `padding: 16px 20px 80px`).
  - Уплотняем `.tg-ucard`: Header `7px 16px` (`min-height: 32px`, `.tg-state-pill` `11.5px`), Body `12px 16px` (`gap: 8px`), Footer `7px 16px`.
  - Унифицируем тулбары и фильтры: `.tg-tabs` и `.tg-search-bar` высотой `32px`, `.tg-subfilter` `26px`, гармоничные отступы поповеров (`#tg-more-popover`, `#tg-prefs-popover`), палитры `#tg-cmdk` и `#tg-sse-toast`.
  - Оформляем пустые состояния списка (`.tg-banner.neutral` внутри `#inbox-region`, `#tasks-list-wrap`, `#agents-list-wrap`, `#proposals-region`, `#specs-region`, `#events-region`) как аккуратную спокойную карточку-заглушку с пунктирной рамкой (`1px dashed var(--border)`), не ломая контракт базового `.tg-banner.neutral`.
- **Волна 2 — Детальные страницы (`/t/{id}`, `/p/{id}`, `/r/{id}`, `/s/{slug}`) и `/team`:**
  - `.tg-aside-card`: единая Soft-UI рамка `1px solid var(--border)` (`box-shadow: none`) и структурированная шапка `.tg-aside-head` (или аккуратный `.tg-aside-title` с нижней линией `1px solid var(--border)`).
  - `/t/{id}` (`thread.html`):
    - `#task-active-agent`: переводим строку активного агента на компактную 3-поясную карточку `.tg-ucard.tg-ucard-compact` (статус справа, технический tray ветки и `$ cmd`, кнопка `Ответить ->` в футере при ожидании).
    - `.tg-doc-card` и `.tg-msg`: приводим к единым четким поясам header (`border-bottom: 1px solid var(--border)`, `padding: 7px 16px`) + чистое body + компактный footer (где есть действия/итог).
    - `.tg-pipeline` + `#task-next-action`: компактная единая шапка статуса задачи.
  - `/p/{id}`, `/r/{id}`, `/s/{slug}` (`action_page.html`, `review_page.html`, `spec_detail.html`): унифицируем `.tg-doc-tabs` с `.tg-tabs`, выравниваем карточки выбора и `.tg-aside-card` с `.tg-aside-head`.
  - `/team` (`team.html`): приводим `.tg-team-table` и `.tg-team-add-panel` к тем же `1px` рамкам, компактным заголовкам и `32px` контролам.

## Non-Goals

- Без изменений REST API, схемы БД, ACL, CSRF, HTMX-потоков и SSE-протокола.
- Без `border-left` полос, без inline `style=""` (строгий CSP) и с сохранением `box-shadow: none` на базовых карточках.

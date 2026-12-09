# Design: ui-universal-card-system

## 1. Universal Card Grammar (`.tg-ucard`)

Все списковые карточки CTX используют единую 3-поясную структуру внутри существующего корневого `<li>` (`.tg-mail-item.tg-ucard`, `.tg-agent-card.tg-ucard`, `.tg-arch-card.tg-ucard`), что сохраняет `ui_enhance.js` (`j`/`k`, `Cmd+K`), HTMX-селекторы и CSS-контракты тестов:

```html
<li class="tg-mail-item tg-ucard [tg-ucard-warn|tg-ucard-danger|tg-ucard-muted|tg-ucard-compact]">
  <header class="tg-ucard-head">
    <div class="tg-ucard-head-start"><!-- Якорь ID / Тип / Фаза / Версия --></div>
    <div class="tg-ucard-head-end"><!-- Единый .tg-state-pill + tabular-nums время --></div>
  </header>
  <div class="tg-ucard-body">
    <!-- Заголовок 16px (+ опц. прогресс справа), пояснение 1-2 строки, макс. 1 контекстный слот -->
  </div>
  <footer class="tg-ucard-foot">
    <div class="tg-ucard-foot-meta"><!-- Кто отвечает + метрики --></div>
    <div class="tg-ucard-foot-actions"><!-- [ghost-danger] [secondary] [primary CTA] --></div>
  </footer>
</li>
```

### CSS-инварианты (Soft UI, Light + Dark)
- `.tg-ucard`: `padding: 0; gap: 0; overflow: hidden; border: 1px solid var(--border); border-radius: var(--radius-lg); background: var(--card); box-shadow: none;`.
- `.tg-ucard-head`: `padding: 10px 20px; border-bottom: 1px solid var(--border); background: var(--card);` — четкая верхняя полоса ориентации.
- `.tg-ucard-body`: `padding: 16px 20px; background: var(--card); display: flex; flex-direction: column; gap: 10px;`.
- `.tg-ucard-foot`: `padding: 10px 20px; border-top: 1px solid var(--border); background: var(--surface);` — четкая нижняя панель ответственности и управления.
- Семантические модификаторы (подсвечивают Header, оставляя Body читаемым, без `border-left` полос):
  - `.tg-ucard-warn`: `border-color: var(--warn-border);` + `.tg-ucard-head { background: var(--warn-bg); border-bottom-color: var(--warn-border); }`.
  - `.tg-ucard-danger`: `border-color: var(--danger-border);` + `.tg-ucard-head { background: var(--danger-bg); border-bottom-color: var(--danger-border); }`.
  - `.tg-ucard-muted`: `background: var(--surface);` + `.tg-ucard-head { background: var(--surface); }` + `.tg-ucard-body { background: var(--card); opacity: 0.94; }`.
  - `.tg-ucard-compact`: уменьшенные отступы (`8px 16px` head/foot, `12px 16px` body).
- Единый статусный бейдж `.tg-state-pill` (`accent`, `ok`, `warn`, `danger`, `neutral`) с точкой `.tg-dot` внутри `.tg-ucard-head-end`.
- В `.tg-ucard-foot-actions`:
  - Действия выстраиваются слева направо по возрастанию приоритета.
  - `.tg-ucard-action-danger` (форма `Освободить`) отделяется легким отступом/разделителем от навигационных кнопок и использует `.tg-btn-ghost-danger`.
  - Quick-кнопки ответа на `/inbox` (`.tg-quick-actions`) переезжают в `.tg-ucard-foot-actions` рядом с `Открыть ->`.
- Базовые блоки `.tg-mail-item`, `.tg-mail-item:hover`, `.tg-agent-card`, `.tg-arch-card`, `.tg-arch-card code` сохраняют все CSS-контракты из `TestWebStyleEditorialPolishCSSContracts` и `TestSoftUIActionTitleAndDirectionalAccents`.

## 2. Маппинг по всем 7 страницам

1. **`/agents` (`internal/api/views/agents.templ`):**
   - Root: `tg-agent-card tg-ucard` (+ `is-waiting tg-ucard-warn` / `is-stale tg-ucard-muted` / `is-conflict tg-ucard-danger`).
   - Header left: тикет (`SDD-139`), фаза (`Реализация`), бейдж `Связь не подтверждена` (если waiting+stale).
   - Header right: `.tg-state-pill` (`Работает` / `Ждет ответа` / `Связь не подтверждена` / `Конфликт`) + heartbeat (`только что`).
   - Body: `.tg-agent-row-main` (заголовок задачи `.tg-agent-task-title` + капсула прогресса `2/3` с `<progress class="tg-agent-progress-bar">`), единый технический tray `.tg-agent-row-meta` (`worktree_key` + `Копировать` + `$ activity`), `StatusNote`, баннер конфликта / `Что дальше`.
   - Footer left (`.tg-ucard-foot-meta`): `Developer 1 · Агент · agy`.
   - Footer right (`.tg-ucard-foot-actions`, в порядке приоритета слева направо): `Освободить` (`.tg-btn-ghost-danger`, только при `CanRelease`), `Тред задачи` (secondary), `Ответить ->` (primary `.tg-btn`, когда `WaitingPagePath != ""`).

2. **`/tasks` (`internal/api/views/tasks.templ`):**
   - Root: `tg-mail-item tg-ucard` (+ `tg-ucard-warn` при `OpenPageCount > 0`).
   - Header left: тикет (`SDD-139`), версия (`v2`), активный агент (`agy · Работает · 2/3`).
   - Header right: `.tg-state-pill` статуса задачи, бейдж открытых страниц (`Открытых страниц: N`), `<time>`.
   - Body: `a.tg-mail-title`, описание `.tg-card-snippet`, живая активность `.tg-task-agent-activity`.
   - Footer left: `Автор`, `Исполнитель`, `Страниц`, `Сообщений`.
   - Footer right: `Вся лента` (muted link), `Согласование` (`.tg-btn.tg-btn-sm` при наличии, иначе скрыто), `Тред задачи ->` (`.tg-btn.secondary.tg-btn-sm`).

3. **`/inbox` (`internal/api/templates/inbox.html`):**
   - Action cards (`ActionItems` и `Items`): `tg-mail-item tg-ucard` (+ `gate-l3 tg-ucard-danger` для L3, `tg-ucard-warn` для открытых action-элементов).
   - Background cards (`BackgroundItems`): `tg-mail-item tg-compact tg-mail-item-muted tg-ucard tg-ucard-compact tg-ucard-muted`.
   - Header left: `GateLabel` (`L2`/`L3`), `TypeLabel`, `TaskLabel`, `RefLabel`, `StaleVersion`.
   - Header right: `.tg-state-pill` статуса + `Ждет ...` / `<time>`.
   - Body: `a.tg-mail-title`, `AttentionReason`, `Subtitle`, `ResponseSummary`.
   - Footer left: `От: Author -> Recipient`, `AudienceLabel`, `Реплик: N`.
   - Footer right: `tg-quick-actions` (если `CanQuickRespond`) + `Открыть ->` (primary `.tg-btn.tg-btn-sm` для action-карточек, `.tg-btn.secondary.tg-btn-sm` для фоновых/закрытых).

4. **`/proposals` (`internal/api/templates/proposals.html`):**
   - Root: `tg-mail-item tg-ucard` (+ `tg-ucard-warn` при `IsPending`, `tg-ucard-danger` при `IsRejected`).
   - Header left: `KindLabel`, `ShortSHA` (кнопка копирования SHA).
   - Header right: `.tg-state-pill` статуса + `<time>`.
   - Body: `.tg-mail-title-plain`, `.tg-card-snippet`, `<details class="tg-doc-details">` (если есть `BodyHTML`).
   - Footer left: `Автор` + badge, `Ревьюер`.
   - Footer right: при `IsPending` — единая кнопка `Открыть согласование ->` (primary `.tg-btn.tg-btn-sm` ссылка или POST-форма).

5. **`/specs` (`internal/api/templates/specs.html`):**
   - Root: `tg-mail-item tg-ucard` (+ `tg-ucard-warn` для `draft`).
   - Header left: `Slug`, `rev N`.
   - Header right: `.tg-state-pill` статуса + `<time>`.
   - Body: `a.tg-mail-title`, `.tg-card-snippet`.
   - Footer left: `Требований`, `Сценариев`, `Мейнтейнер`, `Утвердил`.
   - Footer right: `.tg-btn.secondary.tg-btn-sm` `Читать спецификацию ->`.

6. **`/architecture` (`internal/api/templates/architecture.html`):**
   - Root: `tg-arch-card tg-ucard` (+ `is-drift tg-ucard-danger` при `DriftedCount > 0`).
   - Header left: `<code>RepoID</code>` + `Kind · Stack · DefaultBranch`.
   - Header right: `.tg-state-pill` (`Актуален` / `Контракт устарел (N)`).
   - Body: название сервиса (`DisplayName`), список зависимостей `.tg-arch-deps` и `Используется в`.
   - Footer (если есть зависимости или потребители): счетчик зависимостей слева и фокус-ссылка `/architecture?repo=...` (`.tg-btn.secondary.tg-btn-sm`) справа.

7. **`/events` (`internal/api/templates/events.html`):**
   - Root: `tg-mail-item tg-compact tg-ucard tg-ucard-compact`.
   - Header left: `KindLabel`, `<code>Kind</code>`, `#Seq`, `spec`, `rev`, `EntityID`.
   - Header right: `.tg-dot` + `<time>`.
   - Body: `.tg-card-title-row` (`a.tg-mail-title` / `.tg-mail-title-plain` + `.tg-event-target-link` справа). Без footer для компактности ленты событий.

## 3. Shared `templ` Helper (`internal/api/views/card.templ`)

Добавляем минимальный переиспользуемый `templ`-файл `internal/api/views/card.templ` с компонентом `StatePill(tone, dotClass, label string)` (переиспользуется в `agents.templ` и `tasks.templ`). Генерация через `go run github.com/a-h/templ/cmd/templ@v0.3.1118 generate`.

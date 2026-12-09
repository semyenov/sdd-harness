# Design: ui-compact-chrome-and-details

## 1. Compact Header & Chrome Contract (Wave 1 — `styles.css` + `editorial_ui_test.go`)

### 1.1 Sticky Topbar (`.tg-topnav`)
- `.tg-topnav`: `max-width: 1240px; padding: 6px 20px; font-size: 13px; gap: 10px; flex-wrap: nowrap;` (высота ~42-44px вместо ~52px).
- Ссылки `.tg-topnav-links a` и кнопки `.tg-nav-action`, `.tg-nav-more-btn`: `min-height: 28px; padding: 4px 8px; font-size: 13px;`.
- `.tg-aside`: `top: 56px; max-height: calc(100vh - 72px);`.

### 1.2 Page Shell & Page Header (`main.tg-shell`, `.tg-page-head`)
- `main.tg-shell`: `max-width: 1240px; margin: 0 auto; padding: var(--space-4) var(--space-5) 80px;` (`16px` сверху вместо `20px`).
- `.tg-page-head`: `margin-bottom: var(--space-3);` (`12px` вместо `16px`).
- `.tg-page-head h1.tg-title`: `font-size: clamp(21px, 1.8vw, 24px); font-weight: 700; letter-spacing: -0.022em; line-height: 1.25; margin-bottom: 2px;`.
- `.tg-page-head .tg-subtitle`: `font-size: 13px; line-height: 1.45; color: var(--muted); max-width: 78ch; margin: 0;`.
- `.tg-detail-head`: `margin-bottom: 14px;`.

### 1.3 Compact Universal Cards (`.tg-ucard`)
- `.tg-ucard-head`: `padding: 7px 16px; min-height: 32px; gap: 6px 12px; font-size: 12px;`.
- `.tg-state-pill, .tg-ucard-head-end .tg-status-inline`: `padding: 1px 8px; font-size: 11.5px; line-height: 1.35;`.
- `.tg-ucard-body`: `padding: 12px 16px; gap: 8px;`.
- `.tg-ucard-body .tg-mail-title, .tg-ucard-body .tg-mail-title-plain, .tg-ucard-body .tg-agent-task-title`: `font-size: 15px; line-height: 1.38;`.
- `.tg-ucard-foot`: `padding: 7px 16px; gap: 8px 14px; font-size: 12px;`.
- `.tg-ucard.tg-ucard-compact .tg-ucard-head`: `padding: 6px 14px; min-height: 28px;`.
- `.tg-ucard.tg-ucard-compact .tg-ucard-body`: `padding: 9px 14px; gap: 5px;`.
- `.tg-ucard.tg-ucard-compact .tg-ucard-foot`: `padding: 6px 14px;`.

### 1.4 Toolbars, Filters, Search (`32px` height standard)
- `.tg-filters-stack`: `gap: 6px; margin-bottom: var(--space-3);`.
- `.tg-tabs`: `background: var(--surface); min-height: 32px; padding: 2px; align-items: center; box-shadow: none;`.
- `.tg-tab`: `min-height: 26px; padding: 3px 10px; font-size: 12.5px;`.
- `.tg-search-bar input.tg-input` и `.tg-btn.tg-btn-search`: `min-height: 32px; height: 32px; font-size: 13px;`.
- `.tg-subfilter .tg-chip`: `min-height: 26px; padding: 2px 9px; font-size: 12px;`.

### 1.5 Empty States, Popovers, Cmd+K, SSE Toast
- Базовый `.tg-banner.neutral` сохраняет `background: transparent; padding-inline: 0;` для обратной совместимости, а внутри списковых контейнеров (`#inbox-region > .tg-banner.neutral`, `#tasks-list-wrap > .tg-banner.neutral`, `#agents-list-wrap > .tg-banner.neutral`, `#proposals-region > .tg-banner.neutral`, `#specs-region > .tg-banner.neutral`, `#events-region > .tg-banner.neutral`) получает спокойное карточное оформление empty-state: `padding: 20px 22px; border: 1px dashed var(--border-strong); border-radius: var(--radius-lg); background: var(--card);`.
- `.tg-popover`, `.tg-cmdk`, `.tg-sse-toast`: синхронизированные компактные отступы, единые `--radius-md`/`--radius-lg` и четкие `1px solid var(--border)`.

## 2. Detail Pages & Team Contract (Wave 2 — Shared CSS Classes + Templates)

### 2.1 Structured Sidebar Cards (`.tg-aside-card`)
- `.tg-aside-card`: `background: var(--card); border: 1px solid var(--border); border-radius: var(--radius-md); padding: 0; overflow: hidden; box-shadow: none;`.
- `.tg-aside-head`: `padding: 8px 14px; border-bottom: 1px solid var(--border); background: var(--surface); display: flex; align-items: center; justify-content: space-between; gap: 8px;`.
- `.tg-aside-head .tg-aside-title`: `margin: 0; font-size: 11.5px; font-weight: 600; letter-spacing: 0.04em; color: var(--muted);`.
- `.tg-aside-body`: `padding: 12px 14px;`.
- Для обратной совместимости карточек без `.tg-aside-body` (например, `TOCDekstop` из `layout.templ`): `.tg-aside-card:not(:has(> .tg-aside-head)) { padding: 12px 14px; }` и `.tg-aside-card:not(:has(> .tg-aside-head)) .tg-aside-title { padding-bottom: 8px; margin-bottom: 10px; border-bottom: 1px solid var(--border); }`.

### 2.2 Thread Page (`/t/{id}` — `thread.html`)
- **Active agent (`#task-active-agent`):** каждая строка агента оформляется как `.tg-ucard.tg-ucard-compact` (+ `.tg-ucard-warn` при `IsWaiting`):
  - Header (`.tg-ucard-head`): слева `ActorName` + `AgentBadge` + `PhaseLabel` + `TaskProgress`, справа `.tg-status-inline` + heartbeat.
  - Body (`.tg-ucard-body`): технический tray `.tg-agent-row-meta` (`WorktreeKey` + `$ ActivitySummary`) и конфликт (если есть).
  - Footer (`.tg-ucard-foot`, только если есть `WaitingPagePath`): кнопка `Ответить ->` (`.tg-btn.tg-btn-sm`) справа.
- **Document cards (`.tg-doc-card`):** переводим на 3-поясную структуру внутри `.tg-doc-card.tg-ucard`:
  - `.tg-ucard-head`: слева `GateLabel`, `RefLabel`, `StaleVersion`, `AudienceLabel`; справа `.tg-status-inline` + время `CreatedAt`.
  - `.tg-ucard-body`: `.tg-doc-title`, `.tg-doc-subtitle`, раскрываемое содержание `.tg-doc-details`, блок ответа `.tg-doc-answer`/`.tg-doc-closed`.
  - `.tg-ucard-foot`: слева `От: CreatedByName -> RecipientName`; справа `<a class="tg-btn secondary tg-btn-sm" href="{{.Path}}">Открыть полностью &rarr;</a>`.
- **Messages & Decision Notes (`.tg-msg`):** единая 2/3-поясная рамка (`padding: 0; overflow: hidden; border: 1px solid var(--border); border-radius: var(--radius-md); background: var(--card);`):
  - `.tg-msg-head`: `padding: 7px 14px; border-bottom: 1px solid var(--border); background: var(--surface);` — автор, бейджи, время и ссылки справа.
  - `.tg-msg-body`: `padding: 12px 14px;`.
  - `.tg-msg-foot` (при наличии кнопок ответа/действий внизу): `padding: 7px 14px; border-top: 1px solid var(--border); background: var(--surface);`.

### 2.3 Action / Review / Spec Detail Pages (`action_page.html`, `review_page.html`, `spec_detail.html`)
- Боковые `.tg-aside-card` переводим на `.tg-aside-head` + `.tg-aside-body`.
- `.tg-doc-tabs` унифицируются со стилем `.tg-tabs` (`background: var(--surface); padding: 3px; border-radius: var(--radius-md); border: 1px solid var(--border);`), активная вкладка `aria-selected="true"` получает `background: var(--card); color: var(--text-strong); border-color: var(--border);`.
- Карточки выбора вариантов (`.tg-opt`) получают четкую `1px solid var(--border)` рамку, аккуратный фокус/выбор (`border-color: var(--accent-border); background: var(--accent-soft);`) и ровное выравнивание клавиши/радиокнопки.

### 2.4 Team Page (`/team` — `team.html`)
- `.tg-team-add-panel` оформляется как структурированная карточка с `.tg-ucard-head` (`Новый участник`) + `.tg-ucard-body` (сетка полей `32px`) + `.tg-ucard-foot` (подсказка слева + primary-кнопка справа).
- `.tg-team-table`: единая `1px solid var(--border)` рамка, плотный `.tg-team-head` на `var(--surface)` (`padding: 8px 16px`), аккуратные строки `.tg-team-row` (`padding: 10px 16px`).

## 3. Parallel Ownership & Safety

- **Worker 1:** `internal/api/templates/styles.css`, `internal/api/editorial_ui_test.go`, `internal/api/compact_chrome_test.go`.
- **Worker 2:** `internal/api/templates/thread.html`, `internal/api/templates/action_page.html`, `internal/api/templates/review_page.html`, `internal/api/templates/spec_detail.html`, `internal/api/templates/team.html`, `internal/api/detail_ui_polish_test.go`.
- Строго без `border-left` (и без слова `border-left` в CSS-комментариях!) и без inline `style=""`.

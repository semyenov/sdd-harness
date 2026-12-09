# Design: ui-agents-card-redesign

## 1. Visual Architecture (3-Zone Editorial Card)

Карточка `.tg-agent-card` на `/agents` приводится к единой редакционной сетке CTX (`4/8/12px` вертикальный ритм, теплые stone-токены из `:root` для светлой и темной тем):

1. **Поверхность и семантика состояния (`.tg-agent-card`, Soft UI без `border-left` и плоский `box-shadow: none` в покое):**
   - `border: 1px solid var(--border)`, `border-radius: var(--radius-lg)`, `padding: 18px 22px`, `background: var(--card)`, `box-shadow: none`.
   - Состояния через CSS-модификаторы (без inline `style=""` и без `border-left` полос, в соответствии с `TestSoftUIActionTitleAndDirectionalAccents` и `TestWebStyleEditorialPolishCSSContracts`):
     - `.is-waiting`: `border-color: var(--warn-border); background: linear-gradient(135deg, var(--warn-bg) 0%, var(--card) 42%);`
     - `.is-stale`: `border-color: var(--warn-border); background: var(--surface);`
     - `.is-conflict`: `border-color: var(--danger-border); background: linear-gradient(135deg, var(--danger-bg) 0%, var(--card) 45%);`
   - `:hover`: `border-color: var(--border-strong); box-shadow: var(--shadow-sm);`.

2. **Зона 1 — Статусный eyebrow (`.tg-agent-card-head`):**
   - Слева `.tg-agent-info`:
     - Статусная капсула `.tg-agent-state-badge` (модификаторы `accent` / `warn` / `danger`) с точкой состояния (`.tg-dot`) и `ag.StateLabel`.
     - Если `ag.PhaseLabel != ""` — спокойный нейтральный тег `.tg-pill`.
     - Если `ag.IsStaleHeartbeat && ag.IsWaiting` — предупреждающий тег `.tg-pill.tg-pill-warn`.
     - Приглушенная строка идентичности `.tg-agent-identity`: `<strong class="tg-agent-actor">{ ag.ActorName }</strong>` + разделитель `·` + `<span class="tg-agent-kind">{ ag.AgentBadge }</span>` (сохраняет точные строки `Developer 1` и `Агент · agy` для операторов и существующих тестов).
   - Справа `.tg-agent-heartbeat-wrap`: `font-variant-numeric: tabular-nums` с существующим `title={ ag.HeartbeatAt }`.

3. **Зона 2 — Заголовок задачи и прогресс (`.tg-agent-row-main`):**
   - В `internal/api/agents_page.go`: перед передачей `views.AgentCard.TaskTitle` применяем `stripMarkdownSnippetNoise(card.TaskTitle)`, чтобы убрать сырые inline-бэктики и `**` из заголовков карточек.
   - В `internal/api/views/agents.templ`:
     - `.tg-agent-task`: тикет-бейдж `.tg-pill.tg-pill-accent` (`SDD-139`) + заголовок-ссылка `.tg-agent-task-title` (`16px`, `font-weight: 650`, `color: var(--text-strong)`, `line-height: 1.38`, hover в `var(--link)`).
     - `.tg-agent-progress`: единая компактная группа с `tabular-nums` счетчиком `.tg-agent-progress-count` (`2/3`) и `<progress class="tg-agent-progress-bar" value=... max=...>`, ширина `112px`, высота `6px`; при `TaskProgressDone == TaskProgressTotal` добавляется класс `.is-complete` (заливка `var(--ok-dot)`).

4. **Зона 3 — Техническая полоса worktree и активности (`.tg-agent-row-meta`):**
   - Единый спокойный tray (`background: var(--surface)`, `border: 1px solid var(--border)`, `border-radius: var(--radius-md)`, `padding: 8px 12px`, `display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px 14px`).
   - Внутри `.tg-agent-worktree`:
     - Компактная SVG-иконка ветки (`.tg-icon.tg-agent-meta-icon`), спокойный моноширинный код `.tg-agent-branch-code` (`background: transparent; color: var(--text); padding: 0; font-size: 12.5px`) с `title={ ag.WorktreeKey }`.
     - Компактная ghost-кнопка копирования `.tg-btn.secondary.tg-btn-xs.tg-agent-copy-btn` с `data-copy-text`, `title="Копировать worktree_key"` и `<span data-copy-label>Копировать</span>`, где `display: inline-flex; align-items: center; gap: 5px` гарантирует чистый зазор между иконкой и текстом.
   - Активность (`ag.ActivitySummary != ""`): `.tg-agent-activity-chip` с моноширинным `<code class="tg-agent-activity-inline">` (спокойный `var(--muted)`, `background: transparent`, `padding: 0`) и приглушенным разделителем.
   - Заметка (`ag.StatusNote != ""`): `.tg-agent-note` (`13px`, `color: var(--muted)`, `line-height: 1.5`).

5. **Зона 4 — Разделенный футер действий (`.tg-agent-actions`):**
   - `display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 10px; padding-top: 12px; border-top: 1px solid var(--border)`.
   - Левая группа `.tg-agent-actions-primary`: `Ответить ->` (если есть `WaitingPagePath`, primary `.tg-btn.tg-btn-sm`) и `Тред задачи` (`.tg-btn.secondary.tg-btn-sm`).
   - Правая группа `.tg-agent-actions-secondary`: форма `POST /leases/release` с кнопкой `.tg-btn.secondary.tg-btn-sm.tg-btn-ghost-danger` (`Освободить`), которая по умолчанию выглядит спокойно (прозрачный фон, приглушенный текст), а при `:hover` / `:focus-visible` подсвечивается в `--danger-bg` / `--danger` / `--danger-border`.

6. **Глобальный фикс выравнивания иконок в `.tg-btn`:**
   - В `button.tg-btn, a.tg-btn` добавляем `display: inline-flex; align-items: center; justify-content: center; gap: 6px;`.

## 2. Backward Compatibility & Security Invariants

- Все существующие тесты (`agents_page_test.go`, `agent_lease_activity_test.go`, `agent_leases_test.go`, `web_ui_visual_audit_test.go`) сохраняют свои проверяемые классы, атрибуты и тексты (`tg-agent-row-main`, `title="Копировать worktree_key"`, `<span data-copy-label>Копировать</span>`, `<progress class="tg-agent-progress-bar"`, `Ответить &rarr;`, `Тред задачи`, `Освободить`, `action="/leases/release"`, `is-waiting`, `is-stale`, `is-conflict`, отсутствие `<details` и `style="`).
- Перегенерация `internal/api/views/agents_templ.go` выполняется штатным `go run github.com/a-h/templ/cmd/templ@v0.3.1118 generate`.
- CSS сохраняет полную совместимость с автоматической и явной темной темой (`:root` / `[data-theme="dark"]`).

# Design: ui-components-wave2

## Architecture

Все изменения относятся к слою SSR-представлений (`internal/api/views/`, `internal/api/templates/`) и клиентского прогрессивного улучшения (`internal/api/templates/ui_enhance.js`), без изменений HTTP-контрактов или схемы БД.

- **Avatar:** Унифицированный компонент `Avatar(variant, label, size string)` в `internal/api/views/components.templ` и согласованная разметка в HTML-шаблонах (`team.html`, `thread.html`, `action_page.html`) с атрибутом `data-avatar-variant`:
  - `human`: инициалы, Neutral (`bg-surface text-text-strong border-border`).
  - `agent`: `AI`, Terracotta (`bg-accent-soft text-accent border-accent-border`).
  - `system`: `L0`, Neutral (`bg-surface text-muted border-border`).
- **Switch:**
  - Центр уведомлений (`nav.templ` + `ui_enhance.js`): кнопка `#tg-notif-push-toggle` с `role="switch"` и `aria-checked`, визуальный трек и бегунок на классах Tailwind v4 (без inline `style=""`).
  - Форма ответа (`thread.html`): чекбокс `#reply-kind` с `role="switch"` и паттерном `sr-only peer` + Tailwind-трек/бегунок, сохраняющий совместимость формы (`name="kind"`, `value="question"` + hidden fallback `reply`).
- **Cmd+K Quick Actions (`ui_enhance.js`):**
  - Выделение общей функции `cycleTheme()` для кнопки `[data-theme-cycle]` и команды `theme:cycle` в палитре `Cmd+K`.
  - Группа «Действия» в `renderCmdk` отображается при пустом запросе и при фильтрации по русским и английским ключевым словам (`keywords`) и содержит команды: смена темы (`Сменить тему (светлая / тёмная / система)`), `Открыть Таймлайн` (`/timeline`), `Открыть Входящие` (`/inbox`), `Открыть Предложения` (`/proposals`).

## Code Map

- `internal/api/views/components.templ` -- компонент `Avatar` и вспомогательные функции классов.
- `internal/api/views/nav.templ` -- использование `Avatar` в `SidebarFooter` и тумблер `role="switch"` для `#tg-notif-push-toggle`.
- `internal/api/templates/team.html` -- унифицированный `human`-аватар участников команды.
- `internal/api/templates/thread.html` -- унифицированные аватары (`human`/`agent`/`system`) в ленте и тумблер `Switch` для «Уведомить».
- `internal/api/templates/action_page.html` -- унифицированный `human`-аватар в блоке решения.
- `internal/api/templates/ui_enhance.js` -- синхронизация `aria-checked` и классов тумблера Push, а также группа «Действия» и `cycleTheme()` в палитре `Cmd+K`.
- `internal/api/ui_components_wave2_test.go` -- автоматизированные тесты для `Avatar`, `Switch`, быстрых команд `Cmd+K` и CSP-инвариантов.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

## Verification Strategy

- `PATH="$HOME/go/bin:$PATH" templ generate -path internal/api/views`
- `PATH="$HOME/go/bin:$PATH" tailwindcss -i internal/api/ui/input.css -o internal/api/templates/styles.css --minify`
- `go vet ./...`
- `go test -race ./internal/api/...`
- `ctx agent arch check --dir .worktrees/feat-ui-components-wave2`

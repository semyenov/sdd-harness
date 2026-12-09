# Capability: ui-agents-card-redesign

## ADDED Requirements

### Requirement: 3-зонная редакционная иерархия карточек `/agents` без сырого Markdown в Soft-UI стиле
The `/agents` operator console SHALL render each active agent card using Soft-UI semantic borders and surface tinting (`.tg-agent-card` and state modifiers `.is-waiting`, `.is-stale`, `.is-conflict`, without directional `border-left` stripes or inline `style=""` attributes), a quiet eyebrow header grouping the status badge, phase pill, actor identity, and heartbeat timestamp, a focal task title styled with editorial heading prominence and stripped of raw inline Markdown syntax (`backticks` and `**`), and a compact tabular progress indicator (`<progress class="tg-agent-progress-bar">`).

#### Scenario: Заголовок задачи очищается от сырых бэктиков и рендерится с редакционной иерархией без inline-стилей
- **GIVEN** активный агент работает над задачей `SDD-139` с заголовком ``Исправление ReferenceError (`fix-cmdk-open-reference-error`)`` и прогрессом `2/3`
- **WHEN** авторизованный пользователь открывает `GET /agents`
- **THEN** HTML карточки содержит очищенный заголовок `Исправление ReferenceError (fix-cmdk-open-reference-error)` внутри `.tg-agent-task-title`, статусный бейдж `.tg-agent-state-badge`, прогресс `<progress class="tg-agent-progress-bar" value="2" max="3">` и не содержит сырых бэктиков или inline-атрибута `style=""`.

### Requirement: Единая техническая полоса worktree и команды с корректным отступом иконки копирования
Each agent card on `/agents` SHALL group the worktree/branch identifier, copy button (`data-copy-text`, `title="Копировать worktree_key"`, `<span data-copy-label>Копировать</span>`), and inline activity summary inside a unified calm metadata tray (`.tg-agent-row-meta`), and `.tg-btn` buttons SHALL use `inline-flex` layout with explicit icon-to-label spacing (`gap`) so icons never touch button labels.

#### Scenario: Карточка содержит техническую полосу worktree/активности и кнопку копирования с отступом
- **GIVEN** активный агент имеет `worktree_key` и `activity_summary`
- **WHEN** авторизованный пользователь открывает `GET /agents` и загружает встроенный `styles.css`
- **THEN** карточка содержит `.tg-agent-row-meta`, `.tg-agent-branch-code`, кнопку копирования `.tg-agent-copy-btn` с `title="Копировать worktree_key"`, а таблица стилей задает `display: inline-flex` и `gap` для `button.tg-btn, a.tg-btn`.

### Requirement: Разделение безопасных и разрушительных действий в футере карточки `/agents`
The `/agents` card footer (`.tg-agent-actions`) SHALL visually separate primary/navigation actions (`.tg-agent-actions-primary`: `Ответить ->`, `Тред задачи`) on the left from the lease release action (`.tg-agent-actions-secondary`: `Освободить` with `.tg-btn-ghost-danger`) on the right, preserving existing ACL and CSRF enforcement on `POST /leases/release`.

#### Scenario: Футер разделяет навигацию и кнопку освобождения lease с сохранением ACL
- **GIVEN** авторизованный владелец lease и другой участник команды без прав освобождения открывают `GET /agents`
- **WHEN** рендерится футер `.tg-agent-actions`
- **THEN** для владельца кнопка `Тред задачи` рендерится в `.tg-agent-actions-primary`, а кнопка `Освободить` с классом `.tg-btn-ghost-danger` рендерится отдельно в `.tg-agent-actions-secondary`, тогда как для пользователя без прав кнопка `Освободить` отсутствует.

# Capability: ui-universal-card-system

## ADDED Requirements

### Requirement: Единая 3-поясная система универсальных карточек `.tg-ucard` на всех списковых страницах CTX
All list pages in CTX (`/agents`, `/tasks`, `/inbox`, `/proposals`, `/specs`, `/architecture`, `/events`) SHALL render cards using the unified `.tg-ucard` component structure with distinct structural bands: `.tg-ucard-head` (top orientation bar separated by a bottom border), `.tg-ucard-body` (clean content band with focal 16px title and optional context slot), and `.tg-ucard-foot` (bottom surface-tinted responsibility and actions band on non-compact cards). Cards SHALL obey CTX Soft-UI invariants (no `border-left` stripes, no inline `style=""` attributes, flat `box-shadow: none` at rest) and semantic tone modifiers (`.tg-ucard-warn`, `.tg-ucard-danger`, `.tg-ucard-muted`, `.tg-ucard-compact`) SHALL tint the header band while preserving a clean readable body.

#### Scenario: Все 7 списковых страниц рендерят структуру `.tg-ucard` без inline-стилей и с сохранением Soft-UI CSS-контрактов
- **GIVEN** авторизованный пользователь и наполненные сущности (агент, задача, входящий чекпоинт, предложение, спецификация, репозиторий, событие)
- **WHEN** пользователь запрашивает `GET /agents`, `/tasks`, `/inbox`, `/proposals`, `/specs`, `/architecture`, `/events` и встроенный `styles.css`
- **THEN** каждая страница рендерит карточки с классами `.tg-ucard`, `.tg-ucard-head`, `.tg-ucard-body` (и `.tg-ucard-foot` на всех страницах кроме компактной ленты `/events`), HTML не содержит `style=""`, а CSS не содержит `border-left` полос.

### Requirement: Фиксированное расположение статуса в правом слоте Header и действий по приоритету в Footer
Every `.tg-ucard` header SHALL place identification anchors (`ticket`, `gate`, `type`, `phase`, `slug`, `repo_id`) in `.tg-ucard-head-start` on the left and the unified status pill (`.tg-state-pill`) plus timestamp in `.tg-ucard-head-end` on the right. Every `.tg-ucard-foot` SHALL place ownership/metrics metadata in `.tg-ucard-foot-meta` on the left and actions in `.tg-ucard-foot-actions` on the right ordered from lowest to highest priority left-to-right (destructive ghost-danger action -> secondary navigation -> single rightmost primary CTA), while keeping existing ACL and CSRF enforcement intact.

#### Scenario: На `/agents` статус расположен в `.tg-ucard-head-end`, владелец в `.tg-ucard-foot-meta`, а действия упорядочены в `.tg-ucard-foot-actions`
- **GIVEN** активный агент в состоянии `waiting_human` с открытой страницей `/p/{id}` и задачей `/t/{id}`
- **WHEN** владелец lease и другой участник команды открывают `GET /agents`
- **THEN** статус `.tg-state-pill` рендерится в `.tg-ucard-head-end`, имя актора и тип агента (`Developer 1`, `Агент · agy`) -- в `.tg-ucard-foot-meta`, а в `.tg-ucard-foot-actions` для владельца кнопка `Освободить` (`.tg-btn-ghost-danger`) стоит левее `Тред задачи` и главной кнопки `Ответить ->` (при этом у пользователя без прав кнопка `Освободить` отсутствует).

#### Scenario: На `/inbox` быстрые кнопки ответа и главная кнопка `Открыть` объединены в `.tg-ucard-foot-actions`
- **GIVEN** открытая страница действия в `/inbox` с доступными быстрыми опциями (`CanQuickRespond`)
- **WHEN** авторизованный пользователь открывает `GET /inbox`
- **THEN** форма `.tg-quick-actions` и основная кнопка `Открыть ->` рендерятся внутри `.tg-ucard-foot-actions` в футере карточки, а не внутри `.tg-ucard-body`.

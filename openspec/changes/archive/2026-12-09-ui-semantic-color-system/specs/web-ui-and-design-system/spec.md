## ADDED Requirements

### Requirement: Единая 5-цветная семантическая матрица бейджей и индикаторов Web UI
Все бейджи, статусы, точки и индикаторы на страницах Web UI (`/inbox`, `/tasks`, `/tasks/{id}`, `/pages/{id}`, `/proposals`, `/proposals/{id}`, `/specs`, `/specs/{slug}`, `/agents`, `/events`, `/team`, а также в навигации) MUST следовать единой 5-цветной семантической матрице (один смысл = один цвет на всех страницах, максимум 1-2 цветных акцента на строку):
1. **Neutral (`bg-surface text-muted border-border`):** `L0 · Инфо`, обычные реплики (`reply`), `Участник`, `SHA-256`, `#Seq`, архивные/закрытые элементы, тип предложения (`note`/`decision`/`spec_delta` в списках).
2. **Terracotta (`bg-accent-soft text-accent border-accent-border`):** главные CTA-кнопки, бейдж/аватар `AI / Агент`, `L1 · Уточнение` (вопрос/поручение), активный пункт меню.
3. **Amber (`bg-warn-bg text-warn-text border-warn-border` / `bg-warn-dot`):** `L2 · Чекпоинт`, `Ожидает решения` / `Pending` / `На ревью`, `Устарело (Stale)`, `Needs Attention`.
4. **Emerald (`bg-ok-bg text-ok-text border-ok-border` / `bg-ok-dot`):** `Утверждено` / `Approved` / `Ответ записан` / `Завершена`, `● Работает` (активный агент), `healthy`.
5. **Crimson (`bg-danger-bg text-danger border-danger-border` / `bg-danger`):** `L3 · Эскалация`, `Отклонено` / `Rejected`, `Конфликт` worktree, `Без связи`, ошибки `4xx/5xx`.

#### Scenario: Бейджи и индикаторы на списковых и детальных страницах используют единую 5-цветную матрицу без нарушения CSP
- **GIVEN** авторизованный пользователь и наполненные сущности (входящие `L0`–`L3`, задачи, предложения в статусах `pending`/`approved`/`rejected`, спецификации, агенты в состояниях `working`/`waiting_human`/`offline`, события, участники команды)
- **WHEN** пользователь открывает `/inbox`, `/tasks`, `/tasks/{id}`, `/pages/{id}`, `/proposals`, `/proposals/{id}`, `/specs`, `/specs/{slug}`, `/agents`, `/events` и `/team`
- **THEN** каждый статус, уровень гейта, тип роли и индикатор состояния использует токены своей семантической группы (`surface/muted`, `accent-soft/accent`, `warn-bg/warn-text`, `ok-bg/ok-text`, `danger-bg/danger`), тип предложения в списках рендерится в Neutral, а HTML не содержит inline `style=""` или внешних `http://` ссылок.

# Change: Единая 5-цветная семантическая матрица бейджей и индикаторов Web UI

## Why
Сейчас на разных страницах Web UI (`inbox`, `thread`, `action_page`, `proposals`, `proposal_detail`, `events`, `spec_detail`, `tasks`, `agents`, `specs`, `team`, `nav`) бейджи, статусы, точки и мета-теги используют разнородные цветовые классы. Например, типы предложений или метаданные могут конкурировать по цвету со статусом, а одинаковые состояния (`L2`, `Pending`, `Stale`, `Approved`, `Rejected`, `L3`, `AI / Агент`) окрашены непоследовательно. Это снижает сканируемость и создает визуальный шум.

## What Changes
- Фиксируется единая 5-цветная семантическая матрица токенов (один смысл = один цвет на всех страницах, максимум 1-2 цветных акцента на строку):
  1. **Neutral (`bg-surface text-muted border-border`):** `L0 · Инфо`, обычные реплики (`reply`), `Участник`, `SHA-256`, `#Seq`, архивные/закрытые элементы, тип предложения (`note`/`decision`/`spec_delta` в списках).
  2. **Terracotta (`bg-accent-soft text-accent border-accent-border`):** главные CTA-кнопки, бейдж/аватар `AI / Агент`, `L1 · Уточнение` (вопрос/поручение), активный пункт меню.
  3. **Amber (`bg-warn-bg text-warn-text border-warn-border` / `bg-warn-dot`):** `L2 · Чекпоинт`, `Ожидает решения` / `Pending` / `На ревью`, `Устарело (Stale)`, `Needs Attention`.
  4. **Emerald (`bg-ok-bg text-ok-text border-ok-border` / `bg-ok-dot`):** `Утверждено` / `Approved` / `Ответ записан` / `Завершена`, `● Работает` (активный агент), `healthy`.
  5. **Crimson (`bg-danger-bg text-danger border-danger-border` / `bg-danger`):** `L3 · Эскалация`, `Отклонено` / `Rejected`, `Конфликт` worktree, `Без связи`, ошибки `4xx/5xx`.
- Выравниваются все шаблоны в `internal/api/templates/` и templ-компоненты в `internal/api/views/` под эту матрицу.
- Перегенерируются `*_templ.go` (при изменении `.templ`) и `internal/api/templates/styles.css` (при изменении Tailwind-классов).

## Impact
- Affected specs: `web-ui-and-design-system`
- Affected code: `internal/api/templates/*.html`, `internal/api/views/*.templ`, `internal/api/views/*_templ.go`, `internal/api/templates/styles.css`
- Без изменений HTTP API, БД и бизнес-логики; строгий CSP сохраняется.

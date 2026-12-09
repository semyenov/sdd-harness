# Design: Единая 5-цветная семантическая матрица Web UI

## Context
CSS-токены для всех 5 семантических групп уже определены в `internal/api/ui/input.css` (`--surface`/`--muted`/`--border`, `--accent-soft`/`--accent`/`--accent-border`, `--warn-bg`/`--warn-text`/`--warn-border`/`--warn-dot`, `--ok-bg`/`--ok-text`/`--ok-border`/`--ok-dot`, `--danger-bg`/`--danger`/`--danger-border`) для светлой и темной тем. Задача — последовательно применить их во всех HTML-шаблонах и `.templ`-компонентах.

## Decisions
1. **Единое соответствие смысл -> цвет**:
   - **Neutral** (`bg-surface text-muted border-border`): `L0`, `reply`, `Участник`, `SHA-256`, `#Seq`, архив/закрыто, тип предложения (`note`/`decision`/`spec_delta` в списках) и прочие структурные метаданные.
   - **Terracotta** (`bg-accent-soft text-accent border-accent-border`): главные CTA, `AI / Агент` (бейдж и аватар), `L1 · Уточнение` (вопрос/поручение), активный пункт меню.
   - **Amber** (`bg-warn-bg text-warn-text border-warn-border` / `bg-warn-dot`): `L2 · Чекпоинт`, `Ожидает решения` / `Pending` / `На ревью` / `В ожидании`, `Устарело (Stale)`, `Needs Attention`, `waiting_human`.
   - **Emerald** (`bg-ok-bg text-ok-text border-ok-border` / `bg-ok-dot`): `Утверждено` / `Approved` / `Ответ записан` / `Завершена`, `Работает` (активный агент), `healthy`.
   - **Crimson** (`bg-danger-bg text-danger border-danger-border` / `bg-danger`): `L3 · Эскалация`, `Отклонено` / `Rejected`, `Конфликт` worktree, `Без связи` (`offline`/`stale` без связи), ошибки `4xx/5xx`.
2. **Ограничение визуального шума**: максимум 1-2 цветных акцента на строку; вспомогательные теги (типы предложений, счетчики, SHA-256, `#Seq`) переводятся в Neutral.
3. **Сборка и CSP**: после правок `.templ` запускается `templ generate -path internal/api/views`, после правок классов Tailwind — `tailwindcss -i internal/api/ui/input.css -o internal/api/templates/styles.css --minify`. Никаких inline `style="..."` и внешних `http://` ссылок.

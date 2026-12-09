---
owned_paths:
  - internal/api/templates/styles.css
  - internal/api/views/card.templ
  - internal/api/views/card_templ.go
  - internal/api/views/agents.templ
  - internal/api/views/agents_templ.go
  - internal/api/views/tasks.templ
  - internal/api/views/tasks_templ.go
  - internal/api/templates/inbox.html
  - internal/api/templates/proposals.html
  - internal/api/templates/specs.html
  - internal/api/templates/architecture.html
  - internal/api/templates/events.html
  - internal/api/agents_page_test.go
  - internal/api/universal_card_test.go
---
# Proposal: ui-universal-card-system

## Why

В веб-интерфейсе CTX сейчас три разных семейства карточек (`.tg-mail-item`, `.tg-agent-card`, `.tg-arch-card`) с несогласованной структурой:

1. Позиция статуса меняется от страницы к странице (слева первым на `/agents`, справа у времени на `/inbox` и `/architecture`, вторым после ID на `/tasks`, `/proposals`, `/specs`).
2. Логика расположения действий конфликтует: на `/agents` главные кнопки стоят слева, а `Освободить` справа; на `/inbox` и `/tasks` главные действия справа; на `/inbox` quick-ответы находятся внутри body; на одних экранах используются кнопки `.tg-btn`, на других — текстовые ссылки.
3. Отсутствуют явные структурные пояса Header / Body / Footer: строки метаданных, заголовка и управления лежат на одной плоскости без визуального разделения зон.

## What Changes

Вводим единый компонент универсальной 3-поясной карточки `.tg-ucard` («Четкие пояса») и переводим на него все 7 списковых страниц CTX (`/agents`, `/tasks`, `/inbox`, `/proposals`, `/specs`, `/architecture`, `/events`):

- **Единый CSS-компонент `.tg-ucard` в `internal/api/templates/styles.css`:**
  - Контейнер `.tg-ucard` (`padding: 0; overflow: hidden; border: 1px solid var(--border); border-radius: var(--radius-lg); background: var(--card); box-shadow: none;`) с Soft-UI модификаторами состояния (`.tg-ucard-warn`, `.tg-ucard-danger`, `.tg-ucard-muted`, `.tg-ucard-compact`) без `border-left` полос и без inline `style=""`.
  - **Пояс 1 — Header (`.tg-ucard-head`):** отделен тонкой линией `1px solid var(--border)` снизу; у `warn` и `danger` карточек семантическая подсветка (`--warn-bg` / `--danger-bg`) применяется именно к Header-полосе, оставляя Body чистым. Слева (`.tg-ucard-head-start`): якорь идентификации (`SDD-139`, `L2`, `slug`, `repo-id`) и тип/фаза. Справа (`.tg-ucard-head-end`): **всегда** единый статусный бейдж `.tg-state-pill` + `tabular-nums` время.
  - **Пояс 2 — Body (`.tg-ucard-body`):** чистый фон `var(--card)`, крупный заголовок (`16px`, `font-weight: 650`, `var(--text-strong)`, опциональный прогресс-бар справа), пояснение (`1-2` строки, `var(--muted)`) и максимум 1 структурированный слот контекста (технический tray worktree/команды, зависимости, баннер конфликта/итога).
  - **Пояс 3 — Footer (`.tg-ucard-foot`):** выделен тонкой линией `1px solid var(--border)` сверху и спокойной подложкой `var(--surface)`. Слева (`.tg-ucard-foot-meta`): люди и счетчики (`Developer 1 · Агент · agy`, `Автор -> Получатель`, `Реплик`, `Сценариев`, `Зависимостей`). Справа (`.tg-ucard-foot-actions`): действия в строгом порядке возрастания приоритета слева направо (`[Опасное ghost-danger]` -> `[Вторичное]` -> `[Единственный Primary CTA ->]`).
- **Переиспользуемые `templ`-компоненты (`internal/api/views/card.templ`):** `StatePill` и хелперы классов для `agents.templ` и `tasks.templ`.
- **Единая разметка на всех 7 страницах** с сохранением всех существующих классов (`.tg-mail-item`, `.tg-agent-card`, `.tg-arch-card`, `a.tg-mail-title`, `data-inbox-id`) для полной обратной совместимости с клавиатурной навигацией `ui_enhance.js` (`j`/`k`, `Cmd+K`), HTMX-обновлениями, ACL, CSRF и существующими тестами.

## Non-Goals

- Без изменений REST API, схемы БД, ACL, CSRF-механики и SSE-протокола.
- Без добавления inline `style=""` (соблюдение строгого CSP) и без `border-left` полос (соблюдение Soft-UI инварианта).
- Без изменения детальных страниц (`/p/{id}`, `/r/{id}`, `/t/{id}`, `/s/{slug}`).

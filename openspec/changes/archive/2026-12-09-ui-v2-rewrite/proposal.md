# Proposal: Полное переписывание Web UI (`ui-v2-rewrite`)

## Why

Текущий Web UI (`internal/api/templates/styles.css` — 5200+ строк, `ui_enhance.js` — 2350+ строк, 10 разрозненных `templates/*.html` + 4 `views/*.templ`) накопился итеративно, стал тяжелым в поддержке и визуально перегруженным. Переписывание UI с нуля на единой дизайн-системе сократит объем CSS/JS в разы и даст цельный, быстрый, плотный интерфейс в стиле GitHub.

## What Changes

1. **Стек без Node.js (соответствует `AGENTS.md`):**
   - **Go `templ`** (`internal/api/views/`): все 14 страниц переписываются на типизированные `templ`-компоненты с единой библиотекой базовых примитивов (`Button`, `Badge`, `StatusDot`, `PageHeader`, `FilterBar`, `EmptyState`, `ListRow`, `Sidebar`, `CmdK`).
   - **Tailwind CSS v4 (standalone CLI binary):** исходник `internal/api/ui/input.css` с `@theme`-токенами (теплый stone + терракотовый акцент `#b5522d` / `#e08a64` + оливковый `--ok` `#3d6342` / `#9ec4a3`, светлая и темная тема) компилируется через `make css` в компактный `internal/api/templates/styles.css`.
   - **HTMX + Alpine.js (vendored `alpine.min.js`):** декларативная интерактивность (поповеры, переключение темы, `⌘K` / `Ctrl+K`, копирование, вкладки документов, мобильный drawer, inline-формы) взамен монолитного 2350-строчного `ui_enhance.js` (остается только тонкий `ui_enhance.js` для SSE, HTMX-индикаторов, `time[data-utc]` и клавиатурных шорткатов).
2. **Визуальная система (`1b github` + `2a fixed container`):**
   - **Фиксированный левый Sidebar (`w-60`)**: бренд `CTX`, кнопка поиска `⌘K`, все 8 разделов всегда на виду (без меню «Еще») со счетчиками справа (`Входящие`, `Задачи`, `Предложения`, `Спецификации`, `Агенты`, `Архитектура`, `События`, `Команда`), профиль и переключатель темы внизу; на мобильных — slide-over drawer.
   - **Фиксированный контейнер контента (`max-w-5xl mx-auto`)** внутри основной области, плотные GitHub-подобные списки-строки (`divide-y` в едином bordered-контейнере вместо раздутых карточек).
3. **Полный переход в одной ветке (`4b`):**
   - Перевод всех 14 страниц (`/login`, `/inbox`, `/tasks`, `/proposals`, `/specs`, `/agents`, `/architecture`, `/events`, `/team`, `/p/{id}`, `/r/{id}`, `/t/{id}`, `/s/{slug}`), удаление старых `templates/*.html` (за исключением встроенных ассетов), обновление UI-тестов.

## Boundaries & Constraints

- **Always:**
  - Ноль Node.js / npm / Bun / TypeScript / Python в репозитории и сборке (`tailwindcss` используется строго как standalone-бинарник, `alpine.min.js` и `htmx.min.js` — vendored в `embed`).
  - Сохранить все существующие URL, HTTP-контракты, POST-формы, CSRF-токены, ACL-изоляцию, CSP-заголовки (с учетом `alpine.min.js` / CSP-совместимого `alpine-csp.min.js` без `unsafe-eval`!), SSE-обновления и `data-*` атрибуты бизнес-логики.
  - Прогнать `make check` и `ctx agent arch check --dir .`.
- **Ask First:**
  - Если для CSP (`script-src 'self'` без `'unsafe-eval'`) потребуется использовать `alpinejs/csp` build или перенести часть выражений в `Alpine.data(...)` — согласовать до ослабления CSP.
- **Never:**
  - Не ослаблять CSP (`unsafe-eval` / `unsafe-inline` для скриптов) и не ломать ACL/CSRF.

## Non-Goals

- Изменение REST API, схемы БД или бизнес-логики `control-plane`.

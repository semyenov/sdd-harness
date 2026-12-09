# Proposal: Улучшение визуальной иерархии хедера TopNav и палитры команд Cmd+K (`polish-topnav-and-cmdk`)

## Why

1. **Хедер (`TopNav`):** активный пункт меню (`Агенты`), кнопка `Еще`, поиск `Переход Ctrl+K` и кнопка профиля `Team Admin` сейчас оформлены в одинаковых прямоугольных рамках, из-за чего активный раздел визуально спорит с кнопками действий; бренд `CTX` не отделен от навигации; счетчик у `Еще` стоит слева, а внутри меню — справа; на macOS показывается `Ctrl+K` вместо `⌘K`.
2. **Палитра команд (`#tg-cmdk`):** правая колонка метаданных `.tg-cmdk-meta` обрезается у правого края модалки, а у активного пункта `box-shadow: inset 2px 0 0 var(--accent)` на скругленном блоке рисует изогнутую «скобку» вместо чистой подсветки.

## What Changes

1. **Хедер (`styles.css`, `ui_enhance.js`):**
   - Отделить логотип `.tg-brand` от ссылок навигации тонким вертикальным разделителем.
   - Убрать лишние рамки у активного пункта навигации (мягкая заливка `var(--surface)` + `font-weight: 600` + `color: var(--text-strong)`), у кнопки `Еще` и у кнопки профиля `Team Admin` (оставив рамку только у поиска `Переход`).
   - Перенести бейдж счетчика `Еще` (`data-count`) вправо от текста (единообразно с остальными пунктами).
   - Подменять текст шортката `.tg-cmdk-trigger .tg-kbd` на `⌘K` на macOS (`navigator.platform` / `userAgentData`) в `ui_enhance.js`.
2. **Палитра команд `#tg-cmdk` (`styles.css`):**
   - Расширить модалку `.tg-cmdk` (`max-width: 640px`), исправить flex-переполнение в `.tg-cmdk-item` / `.tg-cmdk-meta` (`flex-shrink: 0` у meta, `text-overflow: ellipsis` у title), чтобы метаданные справа никогда не обрезались.
   - Заменить изогнутый `box-shadow: inset 2px 0 0 var(--accent)` у `.tg-cmdk-item.is-active` на чистую подсветку `background: var(--accent-soft); color: var(--text-strong);`.

## Boundaries & Constraints

- **Always:**
  - Сохранять существующую DOM-структуру `TopNav` и все ID (`#tg-nav-inbox`, `#tg-nav-agents`, `#tg-nav-more-btn`, `#tg-more-popover`, `#tg-prefs-popover`, `#tg-cmdk`), чтобы не ломать существующие тесты и HTMX.
  - Прогонять `make check` и `ctx agent arch check --dir .`.
- **Ask First:**
  - Если потребуется менять набор пунктов в `TopNav` (может затронуть тесты `simplify_web_ui_test.go`).
- **Never:**
  - Не добавлять внешние зависимости.

## Non-Goals

- Изменение маршрутов или логики поиска `/api/v1/ui/search`.

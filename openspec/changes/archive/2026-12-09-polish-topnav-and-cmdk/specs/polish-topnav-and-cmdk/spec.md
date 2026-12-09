# Spec Delta: polish-topnav-and-cmdk

## ADDED Requirements

### Requirement: Визуальная иерархия хедера TopNav
The TopNav header in `internal/api/templates/styles.css` MUST separate the brand mark from navigation links, render secondary header triggers (`.tg-nav-more-btn`, `.tg-prefs-btn`) in a borderless ghost style so they do not compete with the active section or search trigger, and display `⌘K` on macOS via `ui_enhance.js`.

#### Scenario: Хедер использует легкую иерархию и ⌘K на macOS
- GIVEN загружены `styles.css` и `ui_enhance.js`
- WHEN проверяются стили хедера и скрипт
- THEN `.tg-nav-more-btn` и `.tg-prefs-btn` используют прозрачную рамку в состоянии покоя, а `ui_enhance.js` заменяет `Ctrl+K` на `⌘K` на macOS

### Requirement: Читаемость и отсутствие обрезания в палитре команд Cmd+K
The command palette `#tg-cmdk` MUST prevent right-edge clipping of `.tg-cmdk-meta` and MUST highlight `.tg-cmdk-item.is-active` with a clean background (`var(--accent-soft)`) instead of a curved directional left inset shadow.

#### Scenario: Палитра команд не обрезает метаданные и подсвечивает активный пункт фоном
- GIVEN загружен `styles.css`
- WHEN проверяются правила `.tg-cmdk`, `.tg-cmdk-item.is-active` и `.tg-cmdk-meta`
- THEN `.tg-cmdk-item.is-active` использует `background: var(--accent-soft)` без `inset 2px 0 0`, а `.tg-cmdk-meta` имеет `flex-shrink: 0` и `text-overflow: ellipsis`

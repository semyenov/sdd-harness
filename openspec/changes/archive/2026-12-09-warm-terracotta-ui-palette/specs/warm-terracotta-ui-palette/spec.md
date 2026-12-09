# Spec Delta: warm-terracotta-ui-palette

## ADDED Requirements

### Requirement: Теплая терракотовая палитра и приглушенный оливковый статус успеха
The Web UI stylesheet (`internal/api/templates/styles.css`) MUST use a warm terracotta accent palette (`#b5522d` light / `#e08a64` dark) and a muted olive-sage success palette (`#3d6342` light / `#9ec4a3` dark) across `:root`, `@media (prefers-color-scheme: dark)`, and `:root[data-theme="dark"]`, with no remaining legacy teal accent tokens (`#096b60`, `#8bdac8`).

#### Scenario: Цветовые токены светлой и темной тем используют терракотовый акцент и приглушенный --ok
- GIVEN таблица стилей `internal/api/templates/styles.css` загружается приложением
- WHEN проверяются CSS-переменные для светлой и темной тем
- THEN `--accent` установлен в `#b5522d` (светлая) и `#e08a64` (темная), `--ok-text` установлен в `#3d6342` (светлая) и `#9ec4a3` (темная), а старые бирюзовые значения `#096b60` и `#8bdac8` отсутствуют

### Requirement: Выровненные отступы и типографическая иерархия
The Web UI stylesheet MUST eliminate double bottom margins in page headers (`.tg-page-head .tg-subtitle` MUST have `margin-bottom: 0`), apply tight display tracking (`-0.025em`) to `.tg-page-head h1.tg-title`, and provide clear card separation (`.tg-mail-item` border and vertical gap).

#### Scenario: Шапки страниц и карточки используют согласованный ритм отступов и типографику
- GIVEN таблица стилей `internal/api/templates/styles.css`
- WHEN проверяются правила `.tg-page-head`, `.tg-page-head h1.tg-title`, `.tg-page-head .tg-subtitle` и `.tg-mail-item`
- THEN `.tg-page-head .tg-subtitle` обнуляет нижний отступ, `.tg-page-head h1.tg-title` задает `letter-spacing: -0.025em`, а `.tg-mail-item` имеет `border: 1px solid var(--border)`

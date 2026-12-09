# Proposal: fix-nav-more-popover-position

## Why

Выпадающее меню «Еще» (`#tg-more-popover`, класс `.tg-popover.tg-nav-more-menu`) наследует фиксированное позиционирование `.tg-popover { top: 56px; right: 24px; }`, рассчитанное на правое меню профиля (`#tg-prefs-popover`). В результате при клике по кнопке «Еще» (`#tg-nav-more-btn`) в левой части шапки меню открывается в правом верхнем углу экрана под `Team Admin`, полностью оторванным от кнопки-триггера.

## What Changes

- В `internal/api/templates/styles.css` привязать `.tg-nav-more-btn` (`anchor-name: --tg-nav-more`) и `.tg-popover.tg-nav-more-menu` (`position-anchor: --tg-nav-more`, `top: anchor(bottom)`, `left: anchor(left)`, `right: auto`, `margin-top: 6px` внутри `@supports (anchor-name: --a)`), не ломая правое позиционирование `#tg-prefs-popover`.
- В `internal/api/templates/ui_enhance.js` добавить кросс-браузерное позиционирование `#tg-more-popover` по `getBoundingClientRect()` кнопки `#tg-nav-more-btn` при открытии (`beforetoggle` / `toggle`) и при `resize`, с ограничением в пределах ширины viewport (`12px` от краев).
- Добавить тест в `internal/api/simplify_web_ui_test.go`, проверяющий CSS-привязку и JS-позиционирование `#tg-more-popover`.

## Boundaries & Constraints

- **Always:**
  - Сохранять правое позиционирование `#tg-prefs-popover` без изменений.
  - Работать в чистом Go + встроенных CSS/JS шаблонах без внешних зависимостей.
- **Ask First:**
  - Если потребуется менять HTML-структуру `topNavShell` или существующие селекторы тестов `editorial_ui_test.go` / `simplify_web_ui_test.go`.
- **Never:**
  - Не добавлять `overflow: hidden` на `.tg-topnav`.

## Non-Goals

- Редизайн шапки или изменение списка пунктов меню «Еще».

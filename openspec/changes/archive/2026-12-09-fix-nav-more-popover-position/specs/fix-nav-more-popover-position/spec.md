# Capability: fix-nav-more-popover-position

## ADDED Requirements

### Requirement: Позиционирование выпадающего меню `#tg-more-popover` под кнопкой `#tg-nav-more-btn`
When пользователь открывает меню «Еще» (`#tg-more-popover`) в верхней навигации, интерфейс SHALL позиционировать поповер непосредственно под кнопкой `#tg-nav-more-btn` (с выравниванием по левому краю кнопки и защитой от выхода за границы viewport), не затрагивая правое позиционирование `#tg-prefs-popover`.

#### Scenario: Ассеты CSS и JS содержат привязку `#tg-more-popover` к `#tg-nav-more-btn`
- **GIVEN** сервер раздает `/static/styles.css` и `/static/ui_enhance.js`
- **WHEN** выполняется тест навигационного меню в `internal/api/simplify_web_ui_test.go`
- **THEN** `styles.css` содержит `anchor-name: --tg-nav-more` и `position-anchor: --tg-nav-more` для `.tg-popover.tg-nav-more-menu`, а `ui_enhance.js` содержит `positionNavMore` с расчетом `getBoundingClientRect()` для `#tg-nav-more-btn`

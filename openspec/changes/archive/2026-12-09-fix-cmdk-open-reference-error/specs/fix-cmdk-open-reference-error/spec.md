# Spec Delta: fix-cmdk-open-reference-error

## ADDED Requirements

### Requirement: Безошибочное открытие палитры команд Ctrl+K / Cmd+K
The `openCmdk()` function in `internal/api/templates/ui_enhance.js` MUST bind `cmdkList` from `getCmdkEls()` before accessing `cmdkList.scrollTop` so that opening the command palette via `Ctrl+K`, `Cmd+K`, or the trigger button does not throw `ReferenceError`.

#### Scenario: openCmdk() деструктурирует cmdkList из getCmdkEls()
- GIVEN пользователь нажимает `Ctrl+K` / `Cmd+K` или кнопку «Переход»
- WHEN вызывается `openCmdk()` в `internal/api/templates/ui_enhance.js`
- THEN `cmdkList` получен из `getCmdkEls()` до обращения к `cmdkList.scrollTop`, и диалог `#tg-cmdk` открывается через `cmdk.showModal()`

### Requirement: Скрытие мобильного оглавления на десктопе
The `.tg-toc-mobile` details element MUST remain `display: none` on desktop viewports so it does not duplicate `.tg-toc-desktop` in the sidebar, and MUST only become visible within the mobile `@media` breakpoint.

#### Scenario: На десктопе details.tg-toc-mobile скрыт
- GIVEN пользователь открывает страницу `/p/{id}` или `/s/{slug}` на десктопе
- WHEN применяются стили `internal/api/templates/styles.css`
- THEN на десктопе для `.tg-toc-mobile` действует `display: none` (без переопределения `display: grid`)

# Proposal: Исправление Ctrl+K и дублирующегося мобильного оглавления (`fix-cmdk-open-reference-error`)

## Why

1. **Не работает `Ctrl+K` / `Cmd+K`:** в `internal/api/templates/ui_enhance.js:630-650` функция `openCmdk()` деструктурирует только `const { cmdk, cmdkInput } = getCmdkEls();`, но на строке 645 обращается к `if (cmdkList) cmdkList.scrollTop = 0;`, вызывая `ReferenceError: cmdkList is not defined` до `cmdk.showModal()`.
2. **Дублирующееся оглавление на десктопе:** в `internal/api/templates/styles.css:3039` дублирующий блок `.tg-toc-mobile { display: grid; ... }` перебивает `.tg-toc-mobile { display: none; }` (строка 923), из-за чего мобильное `<details class="tg-toc-mobile">Оглавление (19)</details>` отображается на десктопе одновременно с боковым оглавлением `.tg-toc-desktop`.

## What Changes

1. В `internal/api/templates/ui_enhance.js` деструктурировать `cmdkList` из `getCmdkEls()` в `openCmdk()`.
2. В `internal/api/templates/styles.css` убрать `display: grid` из десктопного правила `.tg-toc-mobile` (строка 3039) и гарантировать `details.tg-toc-mobile { display: none; }` на десктопе (показывать только в mobile `@media`).
3. Добавить регрессионный тест `internal/api/cmdk_open_test.go`, проверяющий оба исправления.

## Boundaries & Constraints

- **Always:**
  - Минимальные точечные фиксы в `ui_enhance.js` и `styles.css` + регрессионный тест.
  - Проверка `make check` и `ctx agent arch check --dir .`.
- **Ask First:**
  - При необходимости менять поведение `Ctrl+K` или структуру оглавления.
- **Never:**
  - Не добавлять внешние JS/CSS-зависимости.

## Non-Goals

- Рефакторинг остальных частей `ui_enhance.js` и `styles.css`.

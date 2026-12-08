# Tasks: fix-topnav-single-row-layout

## Phase 1: HTML and CSS Implementation

- [x] **1.1 Обновить разметку кнопок действий в `hubTopNavHTML` (`internal/api/page_templates.go`)**
  - Добавить классы `tg-cmdk-trigger` и обертку `<span class="tg-cmdk-label">Переход</span>` на кнопку быстрого перехода с сохранением `data-open-cmdk`, `<span class="tg-kbd">Ctrl+K</span>` и `aria-label="Быстрый переход"`.
  - Добавить классы `tg-prefs-btn`, обертку `<span class="tg-prefs-label">` и HTML-экранированный атрибут `title` на кнопку профиля с сохранением `popovertarget="tg-prefs-popover"` и `aria-label="Меню темы и профиля"`.
  - Убедиться, что не добавлено ни одного inline `style="..."` и все 7 ссылок и живые бейджи (`#tg-nav-inbox`, `#tg-nav-agents`, `#tg-nav-proposals`) сохранены без изменений.
  - Проверка: `go test -race ./internal/api/... -run TestEditorialUI`

- [x] **1.2 Обновить стили `.tg-topnav` и адаптивные брейкпоинты в `internal/api/templates/styles.css`**
  - Настроить однострочную десктопную раскладку `.tg-topnav` (`max-width: 1240px`, `flex-wrap: nowrap`), `.tg-topnav-left` (`flex-wrap: nowrap`, `min-width: 0`), `.tg-topnav .tg-brand` (`flex-shrink: 0`, `white-space: nowrap`), `.tg-topnav-links` (`flex-wrap: nowrap`, `min-width: 0`, `overflow-x: auto`), `.tg-topnav a` (`white-space: nowrap`, уплотненные `padding`/`gap`) и `.tg-topnav-right` (`flex-shrink: 0`).
  - Добавить стили `.tg-prefs-btn` / `.tg-prefs-label` (`max-width`, `overflow: hidden`, `text-overflow: ellipsis`, `white-space: nowrap`) и компактный вид `.tg-cmdk-trigger` с медиа-запросом `@media (min-width: 960px) and (max-width: 1160px)` для скрытия `.tg-cmdk-label`.
  - Настроить `@media (max-width: 959px)` для переноса `.tg-topnav-links` в отдельную прокручиваемую строку под брендом и правыми кнопками без наезжания элементов, сохранив существующий блок `@media (max-width: 640px)` (включая `.tg-topnav-right .tg-kbd { display: none; }`).
  - Проверка: `go test -race ./internal/api/... -run TestEditorialUI`

## Phase 2: Automated Tests and Verification

- [x] **2.1 Добавить автоматизированные тесты в `internal/api/editorial_ui_test.go`**
  - Покрыть тестами все OpenSpec `Scenario:` из `specs/action-pages/spec.md`: однострочный десктопный CSS-контракт (`.tg-topnav` с `max-width: 1240px` и `flex-wrap: nowrap`, `white-space: nowrap`, `.tg-topnav-right` с `flex-shrink: 0`), компактный режим `960px-1160px` (`.tg-cmdk-label { display: none; }` с сохранением `aria-label` и `Ctrl+K`), усечение длинного имени профиля `.tg-prefs-label` с экранированным `title`, адаптивные правила `< 960px` и `<= 640px`, отсутствие inline `style="..."` и внешних URL.
  - Проверка: `go test -race ./internal/api/... -run 'TestEditorialUI|TestUnifiedHub'`

- [x] **2.2 Полная верификация репозитория и спецификации**
  - Выполнить `go vet ./...`, `go test -race ./...` и `./bin/ctx agent spec validate --dir . --change fix-topnav-single-row-layout`.

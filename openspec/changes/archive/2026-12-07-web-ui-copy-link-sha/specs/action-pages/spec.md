# Capability: action-pages

## ADDED Requirements

### Requirement: Копирование канонической ссылки на страницах `/p/{id}` и `/s/{slug}`
When an authenticated user views `GET /p/{id}` or `GET /s/{slug}`, `control-plane` SHALL render a "Скопировать ссылку" action button (`button.tg-aside-link`) in the sidebar `.tg-aside-actions` with `data-copy-url` pointing to the canonical page path (`/p/<id>` or `/s/<slug>`), alongside existing `.tg-copyable` SHA-256 copy controls, and the embedded `ui_enhance.js` SHALL resolve `data-copy-url` against `window.location.origin` and copy the resulting absolute URL using the existing clipboard helper with plain-HTTP fallback and temporary visual feedback (`is-copied`).

#### Scenario: Кнопка копирования канонической ссылки на `/p/{id}` и сохранение копирования SHA-256
- **GIVEN** опубликованная страница действия `ActionPage` с идентификатором `<id>` и авторизованный по `sdd_session` пользователь
- **WHEN** пользователь открывает `GET /p/<id>`
- **THEN** HTML-страница содержит в блоке `.tg-aside-actions` кнопку `button.tg-aside-link` с атрибутом `data-copy-url="/p/<id>"` и подписью `[data-copy-label]` «Скопировать ссылку», сохраняет существующие `.tg-copyable` кнопки с `data-copy-text` для полного SHA-256, а встроенный скрипт содержит обработчик `[data-copy-url]`.

#### Scenario: Кнопка копирования канонической ссылки на `/s/{slug}` доступна независимо от прав утверждения
- **GIVEN** спецификация OpenSpec со slug `<slug>` в `control-plane` и авторизованный пользователь (как с правом утверждения, так и без него)
- **WHEN** пользователь открывает `GET /s/<slug>`
- **THEN** HTML-страница всегда отображает блок `.tg-aside-actions` с кнопкой `button.tg-aside-link` (`data-copy-url="/s/<slug>"`, подпись «Скопировать ссылку»), сохраняет существующие `.tg-copyable` элементы для `slug` и `SHA-256` и не раскрывает страницу неавторизованному браузеру без `sdd_session`.

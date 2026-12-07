# Proposal: Удобный UX назначения мейнтейнеров возможностей на /specs

## Why

На странице `/specs` блок «Мейнтейнеры возможностей (MAINTAINERS)» сейчас заставляет администратора вручную вбивать имя capability (`например action-pages`) в текстовое поле, хотя все спецификации уже перечислены выше на этой же странице, а форма назначения растянута в 3 вертикальных блока. Это делает настройку маршрутизации ревью медленной и подверженной опечаткам.

## What Changes

- Отображать на каждой карточке спецификации в `/specs` бейдж текущего мейнтейнера (`Мейнтейнер: <Имя>` или `Без мейнтейнера`), заполняемый из таблицы `capability_maintainers` в `handleGetSpecsHTML` без дополнительных N+1 запросов.
- Заменить разрозненный список + громоздкую форму в секции «Мейнтейнеры возможностей (MAINTAINERS)» на компактную таблицу всех известных capabilities (объединение slug спецификаций и записей `capability_maintainers`):
  - для `IsAdmin` в каждой строке -- компактный inline `<select>` с предвыбранным текущим мейнтейнером + кнопка «Сохранить» (`POST /specs/maintainers`) и кнопка «Снять» (`POST /specs/maintainers/delete`, если мейнтейнер назначен);
  - для остальных пользователей -- компактное отображение текущего мейнтейнера (или «Не назначен»).
- Для добавления произвольной/новой capability оставить под таблицей компактную однострочную форму (CSS grid `1fr 1fr auto`) с `<datalist id="maint-capabilities-list">` из существующих slug спецификаций.
- Добавить компактные стили `.tg-maint-table`, `.tg-maint-row`, `.tg-maint-inline-form` и `.tg-maint-add-row` в `internal/api/templates/styles.css` (с адаптивным переносом на узких экранах).

## Boundaries & Constraints

- **Always:**
  - Чистый Go SSR (`html/template` + `styles.css`), без Node.js/SPA/внешнего JS; все формы работают через `POST /specs/maintainers` и `POST /specs/maintainers/delete` с `csrf_token` и проверкой `IsAdmin`.
  - Сохранить существующие атрибуты `action="/specs/maintainers"`, `action="/specs/maintainers/delete"`, имена полей `capability`, `reviewer_actor_id`, `csrf_token` для полной совместимости с существующими тестами.
- **Ask First:**
  - Изменение REST API `/api/v1/maintainers` или прав доступа для не-администраторов.
- **Never:**
  - Не показывать формы изменения/удаления мейнтейнеров не-администраторам (`IsAdmin == false`).

## Non-Goals

- Изменение REST API `/api/v1/maintainers` или схемы таблицы `capability_maintainers`.
- Добавление множественных мейнтейнеров на одну capability.

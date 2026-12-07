# Capability: action-pages

## ADDED Requirements

### Requirement: Копирование SHA и идентификаторов кликом по токену с пунктирной обводкой
When `control-plane` renders SHA-256 digests or copyable identifiers in Go SSR sidebars, footers, or overview cards (`/s/{slug}`, `/p/{id}`, `/r/{id}`, `/specs`, `/proposals`), it SHALL omit separate `"Копировать"` / `"Копировать SHA"` buttons next to the digest and SHALL render the token itself as an accessible `<button type="button" class="tg-copyable" data-copy-text="...">` styled with a dashed border (`border: 1px dashed`) that copies the full value on click while preserving the copy-code control (`data-copy-code`) on fenced code blocks.

#### Scenario: Токены SHA копируются по прямому клику без отдельной кнопки «Копировать»
- **GIVEN** опубликованная спецификация `/s/{slug}` и страница действия `/p/{id}` с известными SHA-256
- **WHEN** авторизованный пользователь открывает `GET /s/{slug}`, `GET /p/{id}` и `GET /specs`
- **THEN** в HTML отсутствуют отдельные кнопки `"Копировать SHA"` и `>Копировать</button>` рядом с SHA, сами токены SHA отрендерены как `class="tg-copyable"` с атрибутом `data-copy-text` содержащим полный 64-символьный SHA-256, в `styles.css` для `.tg-copyable` задана пунктирная обводка `dashed`, а кнопки копирования блоков кода `data-copy-code` сохранены.

### Requirement: Заполнение превью и счетчиков карточек `/specs` из связанного материала при пустом `BodyText`
When `control-plane` renders `GET /specs` and a `SpecRecord` has an empty `BodyText` with a non-empty `SourceMaterialID`, it SHALL load the referenced material and, if it is `ExposureActive` in zone `confirmed` or `team`, extract the card excerpt, requirement count, and scenario count from the material body so PostgreSQL-backed `/specs` cards display informative summaries without leaking revoked or quarantined materials.

#### Scenario: Карточка `/specs` показывает отрывок и счетчики из активного материала, скрывая отозванный материал
- **GIVEN** в хранилище есть спецификация со ссылкой `SourceMaterialID` на активный `confirmed`-материал (с 2 `### Requirement:` и 3 `#### Scenario:`) и спецификация со ссылкой на отозванный (`revoked`) материал, при пустом `SpecRecord.BodyText`
- **WHEN** авторизованный пользователь открывает `GET /specs`
- **THEN** карточка первой спецификации отображает отрывок текста, `Требований: 2` и `Сценариев: 3`, а содержимое отозванного материала не раскрывается в превью второй карточки.

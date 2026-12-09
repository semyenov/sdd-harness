# Capability: soft-web-ui

## ADDED Requirements

### Requirement: Общая визуальная система всех SSR-экранов
The UI SHALL provide local warm neutral and teal themes, labeled utility icons, readable list metadata and document hierarchy across all list, detail and login pages. Long content SHALL wrap or scroll locally on narrow viewports.

#### Scenario: Адаптивная рабочая поверхность
- **GIVEN** списки с длинными названиями, схема архитектуры, формы, спецификация, тред, согласование и ревью
- **WHEN** страницы открывают на 390 и 1440 px в обеих темах
- **THEN** основной документ не прокручивается по горизонтали, действия доступны, обычный текст имеет контраст от 4.5:1, заголовок согласования представлен один раз в видимой иерархии.

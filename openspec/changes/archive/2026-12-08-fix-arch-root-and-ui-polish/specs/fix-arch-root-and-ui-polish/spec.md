# Capability: fix-arch-root-and-ui-polish

## ADDED Requirements

### Requirement: Корректная проверка `stdlib_only` для корневого пакета модуля `.`
When корневой пакет модуля (`.`) помечен `stdlib_only: true` в `openspec/architecture.yaml`, `CheckArchitecture` SHALL игнорировать собственный пакет компонента в выводе `go list -deps -json` и проверять только внешние зависимости.

#### Scenario: `TestCheckArchitectureSddHarness` проходит с корневым пакетом `embed`
- **GIVEN** `embed_skills.go` в корне модуля и компонент `embed` (`packages: ["."]`, `stdlib_only: true`)
- **WHEN** выполняется `CheckArchitecture`
- **THEN** `C3Status == "passed"` и `len(Violations) == 0`

### Requirement: Однострочная панель вкладок OpenSpec и предотвращение обрезания правого края топбара
When отображается страница `/p/{id}` с длинным именем спецификации, `.tg-doc-tabs` SHALL оставаться в одной строке с горизонтальной прокруткой без переноса кнопки «Показать все целиком», а `.tg-topnav` SHALL ограничиваться шириной viewport (`width: 100%; overflow: hidden;`), не допуская обрезания кнопки профиля.

#### Scenario: CSS содержит правила однострочного `.tg-doc-tabs` и ограничения ширины `.tg-topnav`
- **GIVEN** встроенный `styles.css`
- **WHEN** проверяются блоки `.tg-doc-tabs` и `.tg-topnav`
- **THEN** `.tg-doc-tabs` задает `flex-wrap: nowrap; overflow-x: auto;` и `.tg-topnav` задает `width: 100%;`

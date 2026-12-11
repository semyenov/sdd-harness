# Capability: openspec-governance

## MODIFIED Requirements

### Requirement: Единый русский язык базовых спецификаций репозитория sdd-harness
В репозитории `sdd-harness` файл `openspec/config.yaml` SHALL задавать `language: ru`, а все базовые спецификации в `openspec/specs/*/spec.md` (включая недавно добавленные требования в `openviking-and-context-pack` и `ctx-cli-and-home`) MUST быть переведены на русский язык без потери требований и сценариев и проходить `ctx agent spec validate --dir .`.

#### Scenario: Полная валидация переведенных базовых спецификаций без остаточных англоязычных блоков
- **GIVEN** в `openspec/config.yaml` установлено `language: ru` и все 53 файла `openspec/specs/*/spec.md` переведены на русский язык без исключений
- **WHEN** выполняется `ctx agent spec validate --dir .`
- **THEN** команда завершается с кодом 0 и выводит `openspec validation OK`

# Capability: remote-sdd-harness

## ADDED Requirements

### Requirement: Исключение нетронутых шаблонных заглушек при архивации OpenSpec
Функция `openspec.ArchiveChange` SHALL определять нетронутые шаблонные дельта-спецификации, созданные `ScaffoldOpenSpecChange`, и при наличии в изменении хотя бы одной реальной дельта-спецификации SHALL пропускать шаблонные заглушки при слиянии в `openspec/specs/`.

#### Scenario: Изменение с реальной дельтой и нетронутой заглушкой не создает пустую capability
- **GIVEN** изменение в `openspec/changes/<slug>/` содержит шаблонный `specs/<slug>/spec.md` и реальную дельту `specs/real-cap/spec.md`
- **WHEN** выполняется `openspec.ArchiveChange`
- **THEN** `openspec/specs/real-cap/spec.md` обновляется, а `openspec/specs/<slug>/spec.md` не создается

#### Scenario: Спецификация с добавленными реальными требованиями не считается заглушкой
- **GIVEN** дельта-спецификация содержит более одного `### Requirement:` (включая реальное требование)
- **WHEN** проверяется `IsScaffoldSpecPlaceholder` и выполняется `ArchiveChange`
- **THEN** файл не трактуется как нетронутая заглушка и корректно архивируется в `openspec/specs/`

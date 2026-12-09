# Delta Specification: harnessd-merge-audit-and-spec-ergonomics (fix-stop-hook-unmanaged-workspace)

## ADDED Requirements

### Requirement: Пропуск OpenSpec Stop-валидации в неуправляемых каталогах без OpenSpec и SDD-сессии
In `PhaseSpec`, `Engine.handleStop` SHALL skip `openspec.ValidateAllActive` and return `DecisionAllow` (`status="unmanaged_workspace"`) when the workspace has no `SpecSlug`, no `.ctx/session.json` session file, no `openspec/config.yaml`, and no `openspec/changes` directory (such as `$HOME` or a non-OpenSpec repository). When any of those markers is present, `handleStop` SHALL continue enforcing `openspec.ValidateAllActive` strictly.

#### Scenario: Агент в домашнем или неуправляемом каталоге не блокируется Stop-хуком
- **GIVEN** агент (`codex`, `agy` или `pi-go`) запущен в каталоге без `.git`, `.ctx/session.json`, `openspec/config.yaml` и `openspec/changes`
- **WHEN** `Engine.Handle` получает событие `EventStop`
- **THEN** `handleStop` возвращает `DecisionAllow` со статусом `unmanaged_workspace` и не требует `openspec/config.yaml`.

#### Scenario: Управляемый SDD-каталог с отсутствующим `openspec/config.yaml` по-прежнему блокируется
- **GIVEN** в каталоге присутствует `.ctx/session.json` (или каталог `openspec/changes`), но отсутствует `openspec/config.yaml`
- **WHEN** `Engine.Handle` получает событие `EventStop` в `PhaseSpec`
- **THEN** `handleStop` возвращает `DecisionContinue` с ошибкой `missing openspec/config.yaml`.

# Delta Specification: openspec-governance

## ADDED Requirements

### Requirement: Пакетная архивация вмерженных изменений из openspec/changes/
Процесс сопровождения `openspec/` MUST архивировать в `openspec/changes/archive/YYYY-MM-DD-<change>/` только те изменения из `openspec/changes/`, чья реализация подтверждена в истории `main` (`git log main`). При архивации все дельта-требования MUST быть слиты в канонические спецификации `openspec/specs/<canonical>/spec.md` без сохранения сырых заголовков `## ADDED|MODIFIED|REMOVED Requirements`, а после архивации всех изменений, использовавших grandfathered-исключения, соответствующие временные записи SHOULD быть удалены из `canonical_capabilities` в `openspec/config.yaml`. Изменения без подтвержденной реализации в `main` MUST NOT архивироваться.

#### Scenario: Архивация подтвержденного вмерженного изменения со слиянием дельты
- **GIVEN** активное изменение `openspec/changes/<change>/` имеет подтвержденный коммит реализации в `main` и валидную дельту для канонической возможности
- **WHEN** выполняется архивация изменения в `openspec/changes/archive/YYYY-MM-DD-<change>/` и запускается `ctx agent spec validate`
- **THEN** дельта-требования присутствуют в `openspec/specs/<canonical>/spec.md` внутри единой секции `## Requirements`
- **AND** исходный каталог `openspec/changes/<change>/` перенесен в `openspec/changes/archive/`, а `ctx agent spec validate` завершается без ошибок

#### Scenario: Отказ от архивации незавершенного изменения без коммита в main
- **GIVEN** активное изменение в `openspec/changes/<wip-change>/` не имеет подтвержденной реализации в `main`
- **WHEN** проводится аудит кандидатов на архивацию по `git log main`
- **THEN** каталог `openspec/changes/<wip-change>/` остается в активных изменениях и не переносится в `openspec/changes/archive/`
- **AND** его незавершенные дельты не сливаются в базовые спецификации `openspec/specs/`

### Requirement: Безошибочная консолидация неканонических capabilities в 11 канонических доменов
Консолидация неканонических каталогов `openspec/specs/<non-canonical>/spec.md` (выявленных командой `ctx agent spec audit`) в 11 канонических capabilities из `openspec/config.yaml` MUST сохранять все блоки `### Requirement:` и все их `#### Scenario:` с соблюдением глаголов RFC 2119 и структуры `GIVEN`/`WHEN`/`THEN`. После переноса исходный неканонический каталог MUST быть удален, `ctx agent spec validate` MUST завершаться без ошибок, а `ctx agent spec audit` MUST фиксировать уменьшение счетчика `non_canonical` ровно на число консолидированных каталогов. Консолидация, приводящая к потере требований или нарушению синтаксиса спецификации, MUST отклоняться валидатором до коммита.

#### Scenario: Консолидация пачки неканонических capabilities без потери требований и сценариев
- **GIVEN** `ctx agent spec audit` сообщает о наличии неканонических capabilities в `openspec/specs/` с известным числом требований и сценариев
- **WHEN** требования и сценарии первой пачки переносятся в целевые канонические файлы `openspec/specs/<canonical>/spec.md`, исходные каталоги удаляются и выполняются `ctx agent spec validate` и `ctx agent spec audit`
- **THEN** `ctx agent spec validate` завершается с нулем ошибок
- **AND** `ctx agent spec audit` показывает уменьшение `non_canonical` на размер пачки при сохранении всех перенесенных требований и сценариев

#### Scenario: Обнаружение невалидной спецификации после некорректной консолидации
- **GIVEN** при переносе блока `### Requirement:` в канонический файл был потерян глагол RFC 2119 или условие `THEN` в `#### Scenario:`
- **WHEN** запускается `ctx agent spec validate`
- **THEN** валидатор завершается с ненулевым кодом возврата и указывает конкретный файл и нарушение
- **AND** изменения не допускаются к коммиту до исправления спецификации

## Scenario -> Test

| Scenario | Verification / Test |
|---|---|
| Архивация подтвержденного вмерженного изменения со слиянием дельты | `internal/openspec/archive_test.go` (`TestArchiveChange`), `ctx agent spec validate` |
| Отказ от архивации незавершенного изменения без коммита в main | Ручная проверка `git log main` по чек-листу `tasks.md` + `ctx agent spec validate` |
| Консолидация пачки неканонических capabilities без потери требований и сценариев | `internal/openspec/audit_test.go` (`TestAuditSpecs`), `ctx agent spec audit`, `ctx agent spec validate` |
| Обнаружение невалидной спецификации после некорректной консолидации | `internal/openspec/validate_test.go` (`TestValidateSpecMarkdown`), `ctx agent spec validate` |

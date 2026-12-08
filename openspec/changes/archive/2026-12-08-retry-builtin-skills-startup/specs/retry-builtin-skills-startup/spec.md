# Capability: retry-builtin-skills-startup

## ADDED Requirements

### Requirement: Устойчивая фоновая публикация встроенных скиллов на старте `control-plane`
When `control-plane` запускается с настроенным `OPENVIKING_URL`, публикация встроенных скиллов SHALL выполняться в фоне с экспоненциальным retry через `cenkalti/backoff/v5` (до 5 попыток) и немедленно прерываться при отмене контекста shutdown.

#### Scenario: Публикация успешно завершается после временной недоступности OpenViking
- **GIVEN** `publishFn`, возвращающая ошибку на первых двух попытках и `nil` на третьей
- **WHEN** вызывается `publishBuiltinSkillsWithRetry`
- **THEN** выполняется ровно 3 попытки и функция завершается без ошибки

# Delta Specification: team-context-hub

## ADDED Requirements

### Requirement: Health-gated стартовая публикация встроенных навыков OpenViking
При запуске `ctx-serve` фоновая публикация встроенных навыков в OpenViking MUST проверять готовность OpenViking через `Health(ctx)` до вызова `PutSkill`, чтобы стартовая недоступность OpenViking не вызывала серию таймаутов и не открывала глобальный circuit breaker для последующих запросов утверждения предложений.

#### Scenario: Публикация навыков ждет готовности Health без вызова PutSkill
- GIVEN OpenViking возвращает ошибку на первые 2 вызова `Health(ctx)` и `nil` на 3-й вызов
- WHEN запускается `publishBuiltinOpenVikingSkillsWithRetry`
- THEN `publishFn` (`PutSkill`) не вызывается во время первых двух неудачных проверок `Health`
- AND после успешного `Health` `publishFn` вызывается ровно 1 раз и завершается без ошибки

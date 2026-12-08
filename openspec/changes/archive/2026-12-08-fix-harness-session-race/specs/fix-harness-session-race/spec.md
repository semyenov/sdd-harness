# Capability: fix-harness-session-race

## ADDED Requirements

### Requirement: Потокобезопасная работа `Engine.Handle` с `SessionBinding`
When несколько конкурентных вызовов `Engine.Handle` обращаются к одной и той же worktree-сессии, обновление метаданных сессии с диска (`refreshSessionFromDisk`) и чтение/изменение полей сессии в обработчиках хуков SHALL быть полностью свободны от гонок данных.

#### Scenario: `TestConcurrentMutatingPreToolAutoClaimNoRace` и весь пакет `internal/harness` проходят под `-race`
- **GIVEN** синхронизированный доступ к `SessionBinding` в `Engine`
- **WHEN** выполняется `go test -race -count=3 ./internal/harness/...`
- **THEN** все тесты (включая `TestConcurrentMutatingPreToolAutoClaimNoRace`) проходят без предупреждений детектора гонок

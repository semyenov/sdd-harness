# Capability: tui-cli

## ADDED Requirements

### Requirement: Детерминированность CLI-тестов человеческих и агентских заголовков независимо от окружения
Автотесты `cmd/ctx`, проверяющие различие заголовков `X-Executor-Kind` между человеческими командами (`ctx ...`) и агентскими (`ctx agent ...`), SHALL явно сбрасывать унаследованные переменные окружения `SDD_AGENT_KIND` и `SDD_SESSION_ID` через `t.Setenv`, чтобы прогон `go test ./cmd/ctx/...` внутри агентской сессии (`agy`, `codex`, `pi-go`) был детерминированным.

#### Scenario: `TestWave4MaintainersHandoffAndDraftAnswerCLI` проходит при `SDD_AGENT_KIND=agy`
- **GIVEN** в окружении процесса выставлена переменная `SDD_AGENT_KIND=agy`
- **WHEN** запускается `go test -count=1 ./cmd/ctx -run TestWave4MaintainersHandoffAndDraftAnswerCLI`
- **THEN** тест изолирует `SDD_AGENT_KIND` и `SDD_SESSION_ID` через `t.Setenv` и проходит без ошибок

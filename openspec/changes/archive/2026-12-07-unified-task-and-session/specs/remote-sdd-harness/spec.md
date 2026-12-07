# Capability: remote-sdd-harness

## ADDED Requirements

### Requirement: SessionBinding MUST Persist Server TaskID and Local Drift Detection MUST Work Alongside SpecID
Файл локальной сессии `.ctx/session.json` (`harness.SessionBinding`) MUST сохранять `task_id` серверной задачи `control-plane`, а детектор локальных изменений `detectLocalSpecChange` MUST проверять `openspec/changes/<SpecSlug>/specs/*/spec.md` всегда при непустом `SpecSlug`, даже если одновременно задан `SpecID`.

#### Scenario: Local spec drift is detected even when SpecID is also set
- **GIVEN** worktree в `phase=implement` имеет и `SpecSlug="demo"`, и `SpecID="spec-1"` с закрепленным `SpecSHA256`
- **WHEN** локальный файл `openspec/changes/demo/specs/team-context-hub/spec.md` изменяется
- **THEN** `harnessd` фиксирует `LOCAL SPEC CHANGED` без взаимного исключения между `SpecID` и `SpecSlug`

### Requirement: Harnessd Guidance MUST Use Canonical DeriveSkillStep and Agent-Safe CLI Hints
`harnessd` и `ctxclient` MUST использовать единую функцию `harness.DeriveSkillStep` для маршрутизации шагов навыка, а подсказки `Next step:` и список `CLI (ctx agent):` в `harnessd` MUST рекомендовать только команды `ctx agent ...` (включая `mail`).

#### Scenario: Guidance lists mail and recommends ctx agent commands
- **GIVEN** worktree находится в `phase=spec` с активным изменением `demo`
- **WHEN** `harnessd` формирует guidance-блок на `BeforeTurn`
- **THEN** подсказка содержит `ctx agent spec validate`, `ctx agent phase implement` и подкоманду `mail` в списке `CLI (ctx agent):`

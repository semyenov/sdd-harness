# Capability Delta: remote-sdd-harness

## ADDED Requirements

### Requirement: Актуальный список подкоманд `ctx agent` и чекпоинтов в inline-контракте `harnessd`
When `harnessd` builds the `SessionStart` or full `BeforeTurn` guidance block (`buildGuidanceBlock`), it SHALL remain strictly within `<= 1800` bytes and SHALL list the current `ctx agent` command surface (`brief`, `start`, `phase`, `task (checklist)`, `team-task`, `log (note)`, `propose`, `checkpoint`, `page`, `mail`, `spec`, `pack`, `search`, `proposal`, `check`, `diff`, `wave`, `finish`, `sync`, `lease`, `handoff`, `maintainers`, `audit`) together with concise reminders to record L0 progress via `ctx agent log`, share discoveries via `ctx agent propose`, and publish full-document checkpoints via `ctx agent checkpoint create`.

#### Scenario: `buildGuidanceBlock` включает новые подкоманды `ctx agent` и соблюдает лимит 1800 байт
- **GIVEN** сессия `harnessd` в worktree с активным изменением OpenSpec
- **WHEN** поступает первый `before_turn` (или `SessionStart`)
- **THEN** `InjectContext` содержит `log (note)`, `propose`, `checkpoint`, `checklist`, `wave`, рекомендацию использовать `ctx agent checkpoint create` и имеет длину `<= 1800` байт, а повторный ход без смены состояния по-прежнему возвращает компактный однострочный якорь без `CLI (ctx agent):`.

# Возможность: remote-sdd-harness

## ADDED Requirements

### Requirement: Детерминированная маршрутизация микрофайла шага навыка sdd-harness
`harnessd` SHALL детерминированно определять текущий микрофайл шага навыка `sdd-harness` (`step-01-brief-and-route.md`, `step-02-spec.md`, `step-03-implement.md`, `step-04-review.md`) по фазе SDD, числу активных изменений, числу открытых задач `tasks.md` и состоянию `LOCAL SPEC CHANGED`, и включать его в `buildGuidanceBlock` (`Skill step: <file>`, в пределах `<= 1800` байт) и в компактный якорь повторного `BeforeTurn` (`step=<file>`).

#### Scenario: Фаза spec с одним активным изменением направляет на step-02-spec.md
- **GIVEN** worktree в фазе `spec` с одним активным изменением в `openspec/changes/`
- **WHEN** `harnessd` формирует `SessionStart` или полный `BeforeTurn`
- **THEN** `InjectContext` (в пределах `<= 1800` байт) содержит `Skill step: step-02-spec.md`

#### Scenario: Фаза implement с открытыми задачами направляет на step-03-implement.md, а при всех закрытых задачах -- на step-04-review.md
- **GIVEN** worktree в фазе `implement` с закрепленным локальным изменением
- **WHEN** в `tasks.md` есть открытые пункты `- [ ]`, а затем все пункты отмечены `- [x]` без `LOCAL SPEC CHANGED`
- **THEN** `harnessd` сначала указывает `Skill step: step-03-implement.md`, а после закрытия всех задач -- `Skill step: step-04-review.md`

#### Scenario: Повторный BeforeTurn включает компактный якорь step=<file>
- **GIVEN** `harnessd` уже выдал полный guidance-блок для текущего состояния сессии
- **WHEN** поступает следующий `BeforeTurn` без смены состояния
- **THEN** компактный однострочный якорь содержит `step=<file>`

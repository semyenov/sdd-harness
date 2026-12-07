# Capability: remote-sdd-harness

## ADDED Requirements

### Requirement: Harnessd MUST Auto-Resolve Single Active Nested Worktree Across Lifecycle Hooks
Когда агент работает из корневого репозитория в холостом состоянии (`phase=spec`, `spec_slug=""`) и в `.worktrees/` присутствует ровно один worktree с файлом сессии `.ctx/session.json` (или `.context/session.json`), находящийся в активной фазе `implement` или `review` с привязанной спецификацией, `harnessd` MUST автоматически резолвить `SessionStart`, `BeforeTurn` и `Stop` на этот worktree (при `phase=spec` корень продолжает показывать сводку `Linked worktrees/tasks`).

#### Scenario: Single active nested worktree is resolved on BeforeTurn and Stop
- **GIVEN** корневой репозиторий находится в `phase=spec` без спецификации, а в `.worktrees/feat-demo/` существует единственный активный worktree в `phase=implement` с утвержденной спецификацией
- **WHEN** `harnessd` обрабатывает `SessionStart`, `BeforeTurn` или `Stop` с `CWD`, равным корню репозитория
- **THEN** движок использует сессию `.worktrees/feat-demo/` (выводит ее фазу, спецификацию и запускает ее проверки на `Stop`)

#### Scenario: Multiple active nested worktrees remain ambiguous and do not hijack root
- **GIVEN** в `.worktrees/` присутствуют два активных worktree с файлами сессий
- **WHEN** `harnessd` обрабатывает `BeforeTurn` с `CWD`, равным корню репозитория
- **THEN** движок оставляет корневую сессию без самовольного переключения на случайный worktree

### Requirement: Harnessd MUST Resolve Real ActorID From Control Plane
При запуске `harnessd` с заданными `ControlPlaneURL` и `Token` (и отсутствующим либо дефолтным `ActorID` равным `"agent-host"`) демон MUST запрашивать реальный `actor_id` через `GET /api/v1/me` и подставлять его вместо placeholder-значений (`dev`, `agent-host`, `unknown`), чтобы целевые SSE-уведомления доставлялись в `BeforeTurn`.

#### Scenario: SSE notice reaches session with resolved real actor ID
- **GIVEN** `control-plane` возвращает `actor.id = "dev-1"` на `GET /api/v1/me`, а локальный `.ctx/session.json` содержит placeholder `actor_id = "dev"`
- **WHEN** `harnessd` получает целевое SSE-уведомление для `dev-1`
- **THEN** `BroadcastNoticeForActors` доставляет уведомление в `PendingNotices` активной сессии

### Requirement: OpenSpec Archive MUST Perform Structural Delta Merge Into Baseline Specs
Функция `ArchiveChange` (`mergeDeltaIntoBaseline`) MUST выполнять структурное слияние секций `## ADDED Requirements`, `## MODIFIED Requirements` и `## REMOVED Requirements` по имени блока `### Requirement: <name>` в единую секцию `## Requirements` базового файла `openspec/specs/<cap>/spec.md`, не оставляя сырых delta-заголовков и дубликатов.

#### Scenario: MODIFIED replaces and REMOVED deletes existing baseline requirement
- **GIVEN** базовая спецификация `openspec/specs/demo/spec.md` содержит `### Requirement: Alpha` и `### Requirement: Beta`
- **WHEN** архивируется изменение с `## MODIFIED Requirements` для `Alpha`, `## REMOVED Requirements` для `Beta` и `## ADDED Requirements` для `Gamma`
- **THEN** итоговый `openspec/specs/demo/spec.md` содержит ровно одну секцию `## Requirements` с обновленным `Alpha` и новым `Gamma`, без `Beta` и без заголовков `## ADDED/MODIFIED/REMOVED Requirements`

# Capability: tui-cli

## ADDED Requirements

### Requirement: CLI-команды управления MAINTAINERS, handoff, consult и draft_answer
The system SHALL provide human commands `ctx maintainers list|set|remove|resolve`, read-only agent commands `ctx agent maintainers list|resolve`, stateful handoff commands `ctx agent handoff create|list|accept|complete|decline`, and mail support for `--kind consult` and `--kind draft_answer` (plus `ctx agent mail draft-answer`) with full JSON output support.

#### Scenario: Команды CLI для мейнтейнеров, handoff и draft_answer работают с control-plane
- **GIVEN** запущен `control-plane` с настроенной задачей и участниками
- **WHEN** пользователь выполняет `ctx maintainers set action-pages --reviewer dev-2`, а агент выполняет `ctx agent maintainers resolve --capability action-pages`, `ctx agent handoff create --task <id> --capability action-pages --summary "..."` и `ctx agent mail draft-answer --task <id> --capability action-pages --body "..."`
- **THEN** команды возвращают корректные структурированные результаты, `handoff create` автоматически резолвит получателя через `MAINTAINERS`, а `draft-answer` возвращает идентификатор и URL созданной `L2` ActionPage

### Requirement: Отображение плана параллельных волн в brief/status и сериализованная блокировка слияния в finish --merge
The system SHALL include `wave_plan` (active wave readiness, `blocked_by`, and independent `owned_paths` overlaps) in `ctx brief`, `ctx status`, and `ctx agent brief`, and SHALL serialize the critical git merge section of `ctx agent finish --merge` across all worktrees using a POSIX `flock` lock file `<git-common-dir>/sdd-merge.lock` released immediately after `git merge --no-edit`.

#### Scenario: Конкурентное выполнение finish --merge из нескольких worktree сериализуется через sdd-merge.lock
- **GIVEN** репозиторий имеет общий `.git` каталог и два непересекающихся feature-worktree, одновременно вызывающих `FinishChange --merge`
- **WHEN** оба процесса входят в секцию слияния одновременно
- **THEN** блокировка `<git-common-dir>/sdd-merge.lock` сериализует выполнение `git merge --no-edit`, оба слияния завершаются последовательно без повреждения `main` и гонки индекса, а при недоступности блокировки в пределах таймаута возвращается понятная ошибка

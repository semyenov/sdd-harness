# Design: Интеграция Волн A и C поверх `main` (`7f3316e`)

## Architecture & Decisions

1. **`internal/openspec/wave_dag.go`:** объединить `AnalyzeActiveWavesAcrossRoots` (из `7f3316e`) с `WaveAnalysisInput`, `ReadArchivedWaveSlugs` и `AnalyzeWaveMetadata` (из Волны C `600a436`), чтобы `AnalyzeActiveWavesAcrossRoots` собирал `archived` и `active` со всех корней с приоритетом первого корня и вызывал `AnalyzeWaveMetadata(active, archived)`.
2. **`internal/ctxclient/workflow.go`:** сохранить расширенные поля `StartFeatureOptions` из `7f3316e` (`OwnedPaths` и др.) и добавить `NoLog bool` + fail-open L0-пульс из Волны A (`bfbda34`).
3. **`cmd/ctx/agent_cmd.go` и `cmd/ctx/main.go`:** объединить поля и команды из `7f3316e` (`Apply`), Волны B (`Auth`, `Doctor`, `Open`), Волны A (`Log`/`note`, `Propose`, `--no-log`, `ProposalCreateCmd --dir --body-file`) и Волны C (`Checkpoint`, `Wave`, `AgentWave`, `aliases:"checklist"`, `AgentDiffCmd --stat|--sha-only|--json`).
4. **Независимые файлы Волны A и Волны C:** перенести полностью из проверенных коммитов `bfbda34` и `600a436` (включая все регрессионные тесты после двойного ревью).

## Code Map

- Волна A: `internal/api/task_mail.go`, `internal/api/inbox_l0_test.go`, `internal/ctxclient/live_journal.go`, `internal/ctxclient/live_journal_test.go`, `internal/ctxclient/workflow.go`, `internal/ctxclient/agent_ops.go`, `cmd/ctx/agent_journal.go`, `cmd/ctx/agent_journal_test.go`, `.agents/skills/sdd-harness/{SKILL.md,step-03-implement.md,step-04-review.md}`.
- Волна C: `internal/openspec/wave_dag.go`, `internal/ctxclient/checkpoint.go`, `internal/ctxclient/checkpoint_test.go`, `internal/ctxclient/diff_report.go`, `internal/ctxclient/wave_ops.go`, `internal/ctxclient/wave_ops_test.go`, `cmd/ctx/agent_checkpoint.go`, `cmd/ctx/wave_cmd.go`, `cmd/ctx/wave_checkpoint_cli_test.go`.
- Общая регистрация CLI: `cmd/ctx/main.go`, `cmd/ctx/agent_cmd.go`.

## Spec Change Log

<!-- Append-only -->

## Review Triage Log

Все находки двойного ревью (`Blind Hunter` + `Edge Case Hunter`) для Волны A (`bfbda34`) и Волны C (`600a436`) были разобраны, исправлены и покрыты регрессионными тестами до интеграции.

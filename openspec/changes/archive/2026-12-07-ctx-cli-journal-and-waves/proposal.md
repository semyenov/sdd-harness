---
wave: 1
depends_on: []
owned_paths:
  - internal/api/task_mail.go
  - internal/api/inbox_l0_test.go
  - internal/openspec/wave_dag.go
  - internal/ctxclient/live_journal.go
  - internal/ctxclient/live_journal_test.go
  - internal/ctxclient/workflow.go
  - internal/ctxclient/agent_ops.go
  - internal/ctxclient/checkpoint.go
  - internal/ctxclient/checkpoint_test.go
  - internal/ctxclient/diff_report.go
  - internal/ctxclient/wave_ops.go
  - internal/ctxclient/wave_ops_test.go
  - cmd/ctx/agent_journal.go
  - cmd/ctx/agent_journal_test.go
  - cmd/ctx/agent_checkpoint.go
  - cmd/ctx/wave_cmd.go
  - cmd/ctx/wave_checkpoint_cli_test.go
  - cmd/ctx/agent_cmd.go
  - cmd/ctx/main.go
  - .agents/skills/sdd-harness/**
---

# Proposal: Интеграция утвержденных Волны A (`ctx-live-journal-and-proposals`) и Волны C (`ctx-agent-ergonomics-and-waves`)

## Problem & Motivation

Волны A (`bfbda34`) и C (`600a436`) были полностью реализованы, прошли двойное ревью (`Blind Hunter` + `Edge Case Hunter`) и утверждены пользователем на CHECKPOINT 1 и CHECKPOINT 2. Пока они завершались, в `main` влились ветки `feat/inbox-triage-and-response`, `feat/ctx-auth-doctor-and-web-first` (Волна B) и `feat/human-agent-coordination-and-ops` (`7f3316e`), затронувшие `internal/openspec/wave_dag.go`, `internal/ctxclient/workflow.go`, `cmd/ctx/agent_cmd.go`, `cmd/ctx/main.go` и `openspec/specs/`.

## Goals

Интегрировать 100% утвержденной функциональности Волны A и Волны C поверх актуального `main` (`7f3316e`) без потери функциональности `feat/human-agent-coordination-and-ops` и Волны B:

1. **Волна A (`ctx-live-journal-and-proposals`):** фикс `/inbox?scope=all&gate=L0` (выборка `status_note`/`decision_note` до `LIMIT 500` и поиск `q` с ACL), `ctx agent log` (`note`), fail-open L0-пульс на `start`/`phase`/`check`/`finish` (`--no-log`), `ctx agent propose` + доработка `ProposalCreateCmd` (`--dir`, `--body-file`, автоподхват `task_id`), обновление `.agents/skills/sdd-harness/`.
2. **Волна C (`ctx-agent-ergonomics-and-waves`):** `ctx agent checkpoint create --stage plan|review [--wait]`, компактные режимы `ctx agent diff --stat|--sha-only|--json`, алиас `ctx agent checklist`, `ctx wave plan|status|up|merge` + read-only `ctx agent wave plan|status` с объединенным `AnalyzeActiveWavesAcrossRoots` / `AnalyzeWaveMetadata`.

## Boundaries & Constraints

- **Always:** сохранить 100% функциональности `7f3316e` (`AnalyzeActiveWavesAcrossRoots`, `ctx apply`, `StartFeature` owned_paths), Волны B (`ctx auth`, `ctx doctor`, `ctx open`), Волны A и Волны C; пройти `go vet`, `go test -race ./...`, `go build ./...`, `openspec validation OK`.
- **Ask First:** любые изменения уже утвержденных контрактов.
- **Never:** терять тесты или функциональность из `main`; нарушать stdlib-only для `cmd/harness-hook`.

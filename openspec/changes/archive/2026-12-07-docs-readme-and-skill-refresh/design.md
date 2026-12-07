# Design: Актуализация `README.md` и `SKILL.md`

## Architecture

Чисто документационное обновление без изменения исполняемого кода. Все добавляемые описания проверяются по реальным исходникам (`Makefile`, `cmd/ctx/agent_cmd.go`, `internal/api/page_templates.go`).

## Code Map

- `README.md`: актуализация раздела подключения команды, `make`-команд локального стенда, описания Go SSR портала и CLI `ctx agent`.
- `.agents/skills/sdd-harness/SKILL.md`: добавление `ctx agent merge-sync` и актуализация раздела `ctx agent ...` и диагностики `lease`/`merge`.

## Spec Change Log

<!-- Append-only engineering spec adjustments -->

## Review Triage Log

- 2026-12-08: blind+edge review pass (self-review on documentation-only change): `intent_gap=0, bad_spec=0, patch=0, defer=0, reject=0`; `addressed_findings`: none. Verified all documented `make` targets against `Makefile` and all `ctx agent` subcommands against `cmd/ctx/agent_cmd.go`.

## Verification Strategy

1. `ctx agent spec validate --dir <wt> --change docs-readme-and-skill-refresh`
2. Сверка каждой упомянутой команды `ctx agent` и `make`-цели с `cmd/ctx/agent_cmd.go` и `Makefile`.
3. `git -C <wt> diff --check`

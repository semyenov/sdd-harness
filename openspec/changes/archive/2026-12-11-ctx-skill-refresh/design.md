# Design: Актуализация навыка CTX

## Architecture

Навык `.agents/skills/ctx/` следует трехуровневой модели Progressive Disclosure стандарта Agent Skills (`agentskills.io`):
1. **Level 1 (Metadata):** YAML frontmatter в `SKILL.md` (`name: ctx`, `description` с явными триггерами и границами применимости).
2. **Level 2 (Core Router):** `SKILL.md` (<= 100 строк) — жесткие правила, карта шагов `step-*.md`, правила контекста/параллелизма и точка входа. Без дублирования длинных списков флагов.
3. **Level 3 (On-Demand References & Steps):**
   - `references/cli-and-ops.md` — полный канонический справочник всех 28 команд `ctx agent`, операторских ограничений и error-recovery процедур.
   - `step-01`..`step-05` — JIT-инструкции конкретного этапа SDD.
   - `evals/evals.json` + фикстуры — регрессионный набор сценариев поведения навыка.

### Матрица покрытия новых/обновленных команд `ctx agent`

| Команда `ctx agent` | Источник в коде | Где документируется |
| --- | --- | --- |
| `handoff create\|list\|accept\|complete\|decline` | `cmd/ctx/agent_handoff.go` | `cli-and-ops.md`, `SKILL.md`, `step-04-review.md` |
| `maintainers list\|resolve` | `cmd/ctx/maintainers.go` | `cli-and-ops.md`, `SKILL.md`, `step-02-spec.md`, `step-04-review.md` |
| `wave plan\|status` | `cmd/ctx/wave_cmd.go` | `cli-and-ops.md`, `SKILL.md`, `step-02-spec.md` |
| `ov status\|consistency\|skills` | `cmd/ctx/ov_cmd.go` | `cli-and-ops.md` (диагностика и контекст) |
| `spec audit [--strict]` | `cmd/ctx/agent_spec_cmd.go` | `cli-and-ops.md`, `step-05-finalize-and-sync.md` |
| `arch init [--force]` | `cmd/ctx/arch_cmd.go` | `cli-and-ops.md` |
| `team-task` | `cmd/ctx/team_task.go` | `cli-and-ops.md` (ссылка на `team-task-chat.md`) |
| `start --ticket --project --wave --owned-path --depends-on` | `cmd/ctx/agent_cmd.go` | `cli-and-ops.md`, `step-01-brief-and-route.md` |
| `brief --dir .` (текст предпочтительнее `--json`) | `cmd/ctx/agent_cmd.go` | `cli-and-ops.md`, `step-01-brief-and-route.md` |

## Code Map

- `.agents/skills/ctx/SKILL.md` — ядро навыка (роутер, жесткие правила, параллелизм).
- `.agents/skills/ctx/references/cli-and-ops.md` — полный справочник 28 команд `ctx agent` и error-recovery.
- `.agents/skills/ctx/step-01-brief-and-route.md` — рекомендация `brief --dir .` и флаги `start`.
- `.agents/skills/ctx/step-02-spec.md` — `wave plan` и `maintainers resolve` на этапе проектирования.
- `.agents/skills/ctx/step-04-review.md` — `maintainers resolve` и `handoff create`.
- `.agents/skills/ctx/step-05-finalize-and-sync.md` — `spec audit` перед финализацией.
- `.agents/skills/ctx/evals/evals.json` и новые фикстуры `evals/*/observations.txt` — покрытие новых сценариев.

## Verification Strategy

1. `ctx agent spec validate --dir <wt> --change ctx-skill-refresh` — валидность OpenSpec.
2. Проверка соответствия всех 28 команд `AgentCmd` (`ctx agent --help`) и записей в `references/cli-and-ops.md`.
3. Проверка валидности JSON в `.agents/skills/ctx/evals/evals.json` и существования всех указанных файлов фикстур.
4. `make check` и `ctx agent arch check --dir <wt>`.

## Spec Change Log

## Review Triage Log

- 2026-12-11: self-review (diff + spec coverage по 28 командам `ctx agent` и `evals/evals.json`): `intent_gap=0, bad_spec=0, patch=0, defer=0, reject=0`, `addressed_findings=none`.

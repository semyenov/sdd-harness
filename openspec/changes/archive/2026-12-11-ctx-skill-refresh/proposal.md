---
new_capability: true
owned_paths:
  - .agents/skills/ctx
---

# Proposal: Актуализация навыка CTX под полный набор команд `ctx agent`

## Why

Навык `.agents/skills/ctx/` (`SKILL.md`, `references/cli-and-ops.md`, `step-*.md` и `evals/`) отстал от реального CLI-интерфейса `ctx agent` (28 команд в `cmd/ctx/agent_cmd.go`). Из-за этого агенты не знают о встроенных read-only и координационных командах (`handoff`, `maintainers`, `wave`, `ov`, `spec audit`, `arch init`, `team-task`, флагах `start --wave/--owned-path/--depends-on/--ticket`), дублируют инструкции между `SKILL.md` и справочником, а также рискуют раздувать контекст вызовом `ctx agent brief --json`.

## What Changes

- Обновить `.agents/skills/ctx/references/cli-and-ops.md`: покрыть все 28 команд `ctx agent` (добавить `handoff`, `maintainers`, `wave`, `ov status|consistency|skills`, `spec audit`, `arch init`, `team-task`, флаги `start --ticket/--project/--wave/--owned-path/--depends-on/--base-ref`), добавить краткий блок диагностики/восстановления (`ov consistency`, `spec audit`, `audit explain`).
- Актуализировать `.agents/skills/ctx/SKILL.md`: сохранить компактный объем (<100 строк, Progressive Disclosure), убрать дублирование синтаксиса команд с `references/cli-and-ops.md`, встроить `wave` / `--owned-path` / `handoff` в блок параллелизма и `maintainers` в ревью/спек.
- Точечно обновить `step-01-brief-and-route.md`, `step-02-spec.md`, `step-04-review.md`, `step-05-finalize-and-sync.md`:
  - `step-01`: явно рекомендовать текстовый `ctx agent brief --dir .` (без `--json`), упоминать `--owned-path`/`--depends-on`/`--wave` при старте параллельных задач.
  - `step-02`: добавить `ctx agent maintainers resolve` и `ctx agent wave plan` при планировании изменений.
  - `step-04`: добавить `ctx agent maintainers resolve` для маршрутизации ревью и `ctx agent handoff create` при передаче задачи.
  - `step-05`: добавить `ctx agent spec audit --dir <wt>` перед финализацией.
- Обновить `.agents/skills/ctx/evals/evals.json` (исправить `skill_name` на `"ctx"`, добавить 2-3 eval-сценария на новые команды: `wave`/`owned-path`, `ov consistency`/`spec audit`, `handoff`/`maintainers`).

## Boundaries & Constraints

- **Always:**
  - Сохранять принцип Progressive Disclosure: `SKILL.md` остается компактным роутером (<= 100 строк), детали флагов и диагностики живут в `references/cli-and-ops.md` (1 уровень вглубь).
  - Документировать только реально существующие команды и флаги из `cmd/ctx/` (без выдуманных флагов).
  - Использовать обычную клавиатурную пунктуацию без декоративных символов.
- **Ask First:**
  - Любые изменения в production-коде `cmd/` или `internal/` (в рамках этого изменения не планируются).
  - Изменение политики `ctx hook` для записи в `.agents/skills/ctx/` (если `ctx hook` заблокирует правку на фазе `implement`, запросить явное разрешение у человека).
- **Never:**
  - Не обходить `ctx hook` / `CTX Daemon` и не ослаблять существующие eval-сценарии.
  - Не добавлять в `ctx agent` описание операторских TTY/governance команд как доступных агенту.

## Non-Goals

- Изменение Go-кода CLI `ctx agent`, `PolicyEngine` или `ctx-serve`.
- Переписывание `step-00-brownfield-discover.md`, `step-03-implement.md`, `step-oneshot.md` или `team-task-chat.md` (если не выявлено противоречий).

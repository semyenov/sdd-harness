# Design: Системный редизайн навыка CTX (v2)

## Architecture

Обновление сохраняет трехуровневую модель Agent Skills (`agentskills.io`) и доводит ее до чистого DRY:
- **Level 1 (Metadata):** `SKILL.md` frontmatter (`name: ctx`, точные триггеры и границы).
- **Level 2 (`SKILL.md`, <= 85 строк):**
  - Жесткие правила (включая единый канонический стандарт `CHECKPOINT`, правило **Видимость работы** и `phase=review` перед `CHECKPOINT 2`).
  - Таблица быстрой маршрутизации не-фичевых запросов (5 строк).
  - Карта шагов `step-00`..`step-05` + `step-oneshot` + `team-task-chat`.
  - Контекст, параллелизм и субагенты.
- **Level 3 (On-demand):**
  - `references/cli-and-ops.md` — канонический справочник всех 28 команд `ctx agent` (включая `start --capability`, `brief --full`, `page wait --full`, текстовый `maintainers list`, алиасы `--task`/`--task-id`) + секция `Failure Modes и ctx hook`.
  - `step-00`..`step-05`, `step-oneshot` — без висячих ссылок и без дублирования шаблона `CHECKPOINT`.
  - `team-task-chat.md` — структурированное руководство по `ctx agent team-task` с сохранением всех правил.
  - `evals/evals.json` — 11 сценариев (добавлены `id: 9, 10, 11` с фикстурами).

### Безопасное применение с учетом `tamper-proof oversight`
Так как `ctx hook` блокирует прямую запись агента в `.agents/skills/ctx/`, все обновленные файлы готовятся внутри `openspec/changes/ctx-skill-v2-redesign/bundle/` в worktree, оператор копирует их одной командой в `.agents/skills/ctx/` и удаляет временный каталог `bundle/`, после чего агент прогоняет проверки и `CHECKPOINT 2`.

## Code Map

- `.agents/skills/ctx/SKILL.md`
- `.agents/skills/ctx/references/cli-and-ops.md`
- `.agents/skills/ctx/step-00-brownfield-discover.md`
- `.agents/skills/ctx/step-01-brief-and-route.md`
- `.agents/skills/ctx/step-02-spec.md`
- `.agents/skills/ctx/step-03-implement.md`
- `.agents/skills/ctx/step-04-review.md`
- `.agents/skills/ctx/step-05-finalize-and-sync.md`
- `.agents/skills/ctx/step-oneshot.md`
- `.agents/skills/ctx/team-task-chat.md`
- `.agents/skills/ctx/evals/evals.json` + 3 новых файла `evals/*/observations.txt`

## Verification Strategy

1. `ctx agent spec validate --dir <wt> --change ctx-skill-v2-redesign`.
2. Проверка длины `SKILL.md` (<= 85 строк), отсутствия висячих ссылок (`Scope Standard`, `tasks.json`, `BlindReviewBundle`) и наличия `--why` во всех примерах `ctx agent start`.
3. Валидация JSON `evals/evals.json` и наличия всех 11 файлов фикстур.
4. `ctx agent arch check --dir <wt>`.

## Spec Change Log

## Review Triage Log

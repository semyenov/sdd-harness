# Tasks: ctx-skill-refresh

- [x] 1. Обновить `.agents/skills/ctx/references/cli-and-ops.md`: добавить команды `handoff`, `maintainers`, `wave`, `ov` (`status`, `consistency`, `skills`), `spec audit`, `arch init`, `team-task`, флаги `start` (`--ticket`, `--project`, `--wave`, `--owned-path`, `--depends-on`, `--base-ref`) и блок диагностики `ov consistency` / `spec audit`.
- [x] 2. Обновить `.agents/skills/ctx/SKILL.md`: актуализировать блок параллелизма (`wave`, `--owned-path`, `handoff`) и ревью (`maintainers`), убрать дублирование синтаксиса с `references/cli-and-ops.md`, сохранив объем <= 100 строк.
- [x] 3. Точечно обновить `.agents/skills/ctx/step-01-brief-and-route.md`, `step-02-spec.md`, `step-04-review.md`, `step-05-finalize-and-sync.md` под текстовый `ctx agent brief --dir .`, `start --owned-path/--depends-on`, `wave plan`, `maintainers resolve`, `handoff create` и `spec audit`.
- [x] 4. Обновить `.agents/skills/ctx/evals/evals.json` (`skill_name: "ctx"`) и добавить фикстуры/сценарии для `wave`/`owned-path`, `ov consistency`/`spec audit` и `handoff`/`maintainers`.
- [x] 5. Выполнить проверку: сопоставить все 28 команд `ctx agent --help` со справочником, провалидировать `evals/evals.json`, запустить `make check` и `ctx agent arch check --dir <wt>`.

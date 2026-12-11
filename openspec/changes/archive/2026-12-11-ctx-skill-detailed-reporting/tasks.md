# Tasks: ctx-skill-detailed-reporting

- [x] 1. Обновить `.agents/skills/ctx/SKILL.md` (<= 85 строк): переработать правила 4 и 6 под подробную поэтапную отчетность в чате (5-10 строк с фактами, файлами, причинами, проверками и следующим шагом), 4 вехи L0 в `/tasks/{id}` и развернутое структурированное резюме на `CHECKPOINT 1/2`.
- [x] 2. Обновить `step-02-spec.md`, `step-03-implement.md`, `step-04-review.md`, `step-05-finalize-and-sync.md`: встроить явные точки подробного отчета и поэтапного `ctx agent log` на каждом шаге.
- [x] 3. Добавить сценарий `id: 12` (`detailed-progress-reporting`) и фикстуру в `.agents/skills/ctx/evals/evals.json`.
- [x] 4. Применить комплект из `bundle/` в `.agents/skills/ctx/` (командой оператора), удалить `bundle/`, выполнить проверки (`spec validate`, `arch check`, `wc -l`, `evals.json`) и опубликовать `CHECKPOINT 2`.

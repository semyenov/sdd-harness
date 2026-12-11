# Tasks: ctx-skill-v2-redesign

- [x] 1. Переработать `.agents/skills/ctx/SKILL.md` (<= 85 строк): убрать фантомные ссылки, добавить таблицу быстрой маршрутизации, правило видимости работы (индикатор этапа, живой чеклист, L0-заметки на вехах, статус фоновых операций), канонический блок `CHECKPOINT`, `start --capability` и `phase=review` перед `CHECKPOINT 2`.
- [x] 2. Обновить `.agents/skills/ctx/references/cli-and-ops.md`: отразить `start --capability`, `brief --full`, `page wait --full`, текстовый `maintainers list`, алиасы `--task`/`--task-id` и добавить секцию failure modes (`ctx hook` в `phase=spec`, `oversight_protected_path`, `dirty main`, `phase=review`).
- [x] 3. Обновить `step-00`, `step-01`, `step-02`, `step-03`, `step-04`, `step-05` и `step-oneshot`: убрать висячие ссылки и копипасту формата `CHECKPOINT`, добавить `--why` + `--capability` в `step-01`/`step-oneshot`, `phase=review` перед `CHECKPOINT 2` и ветку `dirty main` в `step-05`.
- [x] 4. Структурировать `.agents/skills/ctx/team-task-chat.md` по четким разделам без потери правил.
- [x] 5. Расширить `.agents/skills/ctx/evals/evals.json` сценариями `id: 9, 10, 11` (`start --capability`, `oversight_protected_path`, `dirty main`) и создать их фикстуры.
- [x] 6. Применить комплект в `.agents/skills/ctx/` (операторским копированием из `bundle/`), удалить `bundle/`, выполнить валидацию (`spec validate`, `arch check`, проверка `evals.json`, отсутствие висячих ссылок) и опубликовать `CHECKPOINT 2`.

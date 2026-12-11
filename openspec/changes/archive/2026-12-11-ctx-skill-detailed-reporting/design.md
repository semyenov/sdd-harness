# Design: Подробная поэтапная отчетность агентов в навыке CTX

## Architecture

Обновляются 6 файлов навыка (все в пределах Progressive Disclosure):
1. `SKILL.md` (<= 85 строк):
   - Правило 4 (`Подробная и прозрачная отчетность в процессе`): задает структуру промежуточного отчета в чате (5-10 строк по делу: этап/прогресс, что найдено с `path:line`, что изменено и почему, фактические проверки `PASS`/`FAIL`, следующий шаг/фон) и 4 вехи `ctx agent log` в `/tasks/{id}`.
   - Правило 6 (`Структурированная полнота в чате, полный OpenSpec на странице`): снимает искусственный лимит `<= 15-20 строк` и требует понятной структуры на чекпоинтах (проблема -> причина -> решение по файлам -> риски/обратимость -> проверки -> ссылки -> выбор).
2. `step-02-spec.md`: после исследования фиксируется L0-веха #1 (`ctx agent log` с первопричиной и планом); на `CHECKPOINT 1` дается развернутое структурированное резюме.
3. `step-03-implement.md`: после каждой логической группы задач (`tasks.md`) выводится подробный промежуточный отчет в чат (измененные файлы + обоснование + тесты) и пишется L0-веха #2 (`ctx agent log`); при падении теста/проверки явно объясняется причина и способ исправления.
4. `step-04-review.md`: в отчете и L0-вехе #3 (`ctx agent log`) подробно перечисляются проверенные зоны, найденные дефекты (`file:line`), как они исправлены и результаты повторных проверок.
5. `step-05-finalize-and-sync.md`: развернутый структурированный отчет на `CHECKPOINT 2` и явный статус фонового `ctx agent finish`.
6. `evals/evals.json` + `evals/detailed-progress-reporting/observations.txt`: сценарий `id: 12`, проверяющий наличие в отчете агента маркера этапа, конкретных `path:line`, обоснования правки, фактических команд/таймингов проверок и следующего шага.

## Code Map

- `.agents/skills/ctx/SKILL.md`
- `.agents/skills/ctx/step-02-spec.md`
- `.agents/skills/ctx/step-03-implement.md`
- `.agents/skills/ctx/step-04-review.md`
- `.agents/skills/ctx/step-05-finalize-and-sync.md`
- `.agents/skills/ctx/evals/evals.json`
- `.agents/skills/ctx/evals/detailed-progress-reporting/observations.txt`

## Verification Strategy

1. `ctx agent spec validate --dir <wt> --change ctx-skill-detailed-reporting`
2. Проверка длины `SKILL.md` (<= 85 строк) и валидности JSON `evals/evals.json` (12 сценариев, все фикстуры на месте).
3. `ctx agent arch check --dir <wt>`

## Spec Change Log

- 2026-12-11 (engineering, KEEP): в `SKILL.md` (правила 2 и 6), `step-03-implement.md` и `step-05-finalize-and-sync.md` добавлено правило копируемых операторских команд в TUI-чате (1 строка <= 72 символов без переносов `\`, для длинных путей -- самоудаляющийся `apply.sh` в `openspec/changes/<slug>/` или короткая команда `ctx apply --bundle`). Причина: TUI `agy` переносит и обрезает длинные многострочные команды при копировании. Чего избегаем: сломанного копирования команд оператором.

## Review Triage Log

- 2026-12-11 (pass 1/5, self-review blind+edge): intent_gap=0, bad_spec=0, patch=0, defer=0, reject=0; addressed_findings=none. Проверены SKILL.md (67 строк <= 85), согласованность правил отчетности и однострочных команд (<= 72 символов) в step-02..step-05, валидность evals/evals.json (12 сценариев, все фикстуры на месте), отсутствие остатков bundle/ и apply.sh.

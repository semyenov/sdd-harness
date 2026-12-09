# Spec Delta: compact-thread-l0-timeline

## ADDED Requirements

### Requirement: Компактное отображение и схлопывание дубликатов L0 в треде задачи
Top-level `status_note` (`L0`) messages without child replies in `/t/{id}` MUST render as compact timeline rows (`.tg-msg-l0`) without reply/quote buttons, and consecutive identical `status_note` messages from the same author MUST be collapsed into a single row displaying a `×N` repeat badge.

#### Scenario: Подряд идущие одинаковые L0-сообщения схлопываются в компактную строку
- GIVEN в треде задачи `/t/{id}` есть 3 подряд идущих `status_note` с одинаковым автором и текстом
- WHEN сервер рендерит страницу `/t/{id}`
- THEN эти 3 записи отображаются одной компактной строкой `.tg-msg-l0` с бейджем `×3` и без кнопок «Ответить» / «Цитировать»

### Requirement: Защита от no-op L0-спама и правило осмысленных заметок в навыке
The CLI `ctx agent phase` MUST NOT emit a duplicate `L0` status note when the worktree is already in the target phase with the same spec, and `.agents/skills/ctx/` MUST document when agents SHOULD vs SHOULD NOT write `ctx agent log` notes.

#### Scenario: Навык фиксирует критерий осмысленных L0-заметок
- GIVEN агент читает `.agents/skills/ctx/SKILL.md` и `step-03-implement.md`
- WHEN решается вопрос о вызове `ctx agent log`
- THEN инструкция явно предписывает писать `L0`-заметку только при наличии полезного сигнала (блокер, риск, смена скоупа, итог этапа) и не писать рутинный шум

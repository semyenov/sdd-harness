# Шаг 3: Реализация и обратная синхронизация спецификации

## Правила

- Базовый каталог `<wt>/openspec/specs/` заморожен политикой `CTX Daemon` -- не редактируйте его напрямую (он обновляется только через `ctx agent finish`).
- Не удаляйте шаблонный `openspec/changes/<slug>/specs/<slug>/spec.md` после `phase implement` -- это меняет `SpecSHA256` и вызывает `LOCAL SPEC CHANGED`.
- Никаких `git push` и удаленных операций без отдельного запроса пользователя.
- Зафиксируйте `baseline_commit` (текущий `HEAD` в `<wt>` через `git -C <wt> rev-parse HEAD`) до начала правок кода -- он понадобится на Шаге 4 для полного diff.
- Не помечайте проверки зелеными без реального запуска команд.

## Инструкции

### 1. Подготовка и контекст

1. Проверьте через `ctx agent brief --dir <wt>`, что `<wt>` находится в `phase=implement` с утвержденной привязкой `<slug>`.
2. При необходимости подтяните дополнительный командный контекст через `ctx agent pack "<запрос>" --full`, `ctx agent search "<запрос>"`, `ctx agent spec get <slug>` или `ctx agent proposal list --status approved`.
3. Запомните `baseline_commit = $(git -C <wt> rev-parse HEAD)`.

### 2. Последовательная реализация задач

1. Проходите пункты `tasks.md` по порядку (`ctx agent task list --dir <wt>`), соблюдая архитектуру и соглашения репозитория.
2. Для каждого нового сценария OpenSpec пишите соответствующие автоматические тесты.
3. По мере выполнения отмечайте задачи через `ctx agent task done <N> --dir <wt>`.
4. При завершении заметного подэтапа или важного промежуточного результата фиксируйте короткую неблокирующую L0-заметку через `ctx agent log --dir <wt> "<краткий итог>"` (только факты без сырых логов, токенов и PII; не засоряет L1/L2).
5. Если по ходу реализации выявлен полезный для команды инвариант, архитектурное решение или ограничение, выносите его на ревью в `/proposals` одной командой `ctx agent propose --dir <wt> "<заголовок>" --kind note|decision --body "..."` (передавайте `--body` inline, т.к. `write_file` за пределами worktree блокируется политикой `CTX Daemon`).
6. Если нужен файл, с которым работает соседний агент (или сработал `file_overlap_conflict`), согласуйте действия напрямую через `ctx agent mail send --task-id <id> --kind consult --to-worktree <branch-or-key> [--to-session <sid>] --body "..."` (ответы через `ctx agent mail reply`, просмотр треда через `ctx agent mail list --task-id <id>`; лимит anti-ping-pong -- `4` хода агентов -> `409 Conflict`).
7. Прогоняйте детерминированные проверки через `ctx agent check --dir <wt>`, проверку C4/C3-границ пакетов через `ctx agent arch check --dir <wt>`, а также профильные и полные тесты проекта (`make check`, `go test -race ./...`).

### 3. Двухзонная система правок во время реализации (Spec Realignment)

Если в ходе реализации сработал триггер **`Ask First`** из `proposal.md` -- немедленно **ОСТАНОВИТЕСЬ (HALT)** и согласуйте решение с человеком до продолжения.

Если реализация потребовала правки спецификации, различайте два типа правок:

1. **Инженерная правка (контракт поведения не меняется -- только `design.md` / `tasks.md`):**
   - Обновите `design.md` (`Architecture`/`Code Map`) и `tasks.md`, добавив append-only запись в `## Spec Change Log` (причина, что изменено, чего избегаем, что сохранить/`KEEP`). `ctx agent spec repin` не требуется, если `specs/*/spec.md` не менялся.
2. **Контрактная правка (меняется поведение, границы `Always`/`Ask First`/`Never` или `specs/*/spec.md`, либо `CTX Daemon` выдал `LOCAL SPEC CHANGED`):**
   - **Не оставляйте скрытый дрейф** между кодом и спецификацией и не трогайте `<wt>/openspec/specs/`.
   - Объясните пользователю причину отклонения и согласуйте новое поведение (предложите 2–3 варианта с рекомендацией, если есть развилка).
   - Обновите `openspec/changes/<slug>/{proposal.md,design.md,tasks.md,specs/<capability>/spec.md}` и допишите запись в `## Spec Change Log` (включая `KEEP`).
   - Проверьте валидность:
     ```bash
     ctx agent spec validate --dir <wt> --change <slug>
     ```
   - Покажите пользователю diff обновленной спецификации (`git -C <wt> diff -- openspec/changes/<slug>/`) и **ОСТАНОВИТЕСЬ (HALT)** для подтверждения.
   - После подтверждения человеком выполните переприкрепление SHA-256:
     ```bash
     ctx agent spec repin <slug> --dir <wt>
     ```
     (Команда обновит закрепленный `SpecSHA256` в `.ctx/session.json` и снимет блокировку `local_spec_changed_blocks_admission` на `Stop`.)
   - Повторно прогоните верификацию (`ctx agent check --dir <wt>`).

### 4. Проверка завершения перед ревью

Перед переходом к Шагу 4 убедитесь, что:
- все задачи реализации в `tasks.md` отмечены `- [x]` (`ctx agent task list --dir <wt>`);
- нет `LOCAL SPEC CHANGED` / `SPEC DRIFT`;
- локальные проверки верификации (`ctx agent check --dir <wt>`, `ctx agent arch check --dir <wt>`, `ctx agent spec validate --dir <wt>`) пройдены без ошибок.
- если вы работаете как субагент в `phase=implement`, после прохождения проверок и снятия `ctx agent diff --dir <wt>` переведите worktree в `phase=review` (`ctx agent phase review --dir <wt>`) перед завершением хода.

## ДАЛЕЕ

Прочитайте полностью и выполните `./step-04-review.md`.

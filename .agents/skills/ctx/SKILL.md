---
name: ctx
description: Единый навык командной работы через CTX (ctx) в Codex, agy и pi-go: командные тикеты, брифинг, brownfield discovery, OpenSpec, реализация, адверсариальное ревью и синхронизация контекста. Использовать при старте интерактивной сессии, планировании/реализации/ревью задач и работе с тикетами; не использовать для одноразовых скриптовых запросов с фиксированным форматом вывода и read-only субагентов.
---

# CTX: Пошаговый рабочий цикл (agy, codex, pi-go)

**Цель:** провести задачу от идеи до проверенного, отрецензированного, заархивированного коммита с обновлением общего контекста (`CTX Hub` + OpenViking), соблюдением policy-ворот `CTX Daemon` и подробной, прозрачной видимостью работы для пользователя.

## Жесткие правила

1. **Пошаговая загрузка (JIT):** читайте текущий `./step-XX-...md` целиком перед действиями; **NEVER** не загружайте несколько `step-*.md` одновременно.
2. **Policy-ворота и защита (`<25 ms`):** **NEVER** не обходите `CTX Daemon` и ворота утверждения; используйте только `ctx agent ...` (полный справочник и failure modes: `./references/cli-and-ops.md` или `ctx agent <cmd> --help`). При `oversight_protected_path` (запись в `.agents/skills/ctx/`, `credentials.json`, `architecture.yaml`) немедленно остановитесь, соберите файлы в `openspec/changes/<slug>/bundle/`, создайте самоудаляющийся `apply.sh` и дайте оператору **одну короткую команду (<= 72 символов, без переносов `\`)**.
3. **Двухзонный контракт:** после `CHECKPOINT 1` `proposal.md` и `specs/<cap>/spec.md` заморожены по SHA-256 (правка только с согласия человека -> `spec validate` -> `spec repin`). `design.md` (`## Spec Change Log`, `## Review Triage Log`) и `tasks.md` -- рабочий инженерный слой.
4. **Подробная и прозрачная отчетность в процессе:** пользователь должен отчетливо видеть ход, логику и результаты работы в чате и в `CTX Hub`:
   - ведите живой чеклист шагов (`update_steps`, если доступен) и начинайте каждый этап или группу задач с маркера `[Шаг X/5 · этап · M/N]`;
   - на каждом этапе, логической группе задач и перед фоновыми командами давайте **структурированный мини-отчет (5-10 строк по делу, без «воды»)**: что исследовано/найдено (`path:line` или логи), какие файлы изменены и зачем (кликабельные `file://`), фактические команды проверок (`PASS`/`FAIL` с таймингами, а при сбое -- первопричина и исправление), следующий шаг или статус фонового процесса;
   - фиксируйте **4 вехи L0** в `/tasks/{id}` через `ctx agent log --dir <wt> "..."`: (1) итог исследования и план, (2) завершение каждой крупной группы задач + тесты, (3) итог ревью/триажа и исправленные находки, (4) блокеры, ожидания или смена подхода.
5. **Единый стандарт CHECKPOINT и SSE-цикл:** на каждом `CHECKPOINT` останавливайтесь и ждите явного ответа человека:
   - перед `CHECKPOINT 1` напишите реальные `proposal.md`, `design.md`, `tasks.md`, `specs/<cap>/spec.md` (без production-кода) и прогоните `ctx agent spec validate`;
   - перед ожиданием `CHECKPOINT 2` переведите worktree в `phase=review` (`ctx agent phase review --dir <wt>`), чтобы Stop hook не перезапускал линтеры во время ожидания;
   - опубликуйте страницу (`ctx agent checkpoint create --stage <plan|review> --dir <wt> --change <slug>` или `ctx agent page create`) и сразу запустите фоновый `ctx agent page wait --id <uuid> --timeout 2h` (`WaitMsBeforeAsync: 500`, `IsDaemon: false`; по умолчанию возвращает компактный ответ без `body_markdown`);
   - если человек ответил текстом в чате или публикуется новая редакция, сразу закройте устаревшую страницу (`ctx agent page close --id <uuid> --reason "..."`); держите не более 1-2 параллельных `page wait`.
6. **Структурированная полнота в чате, полный OpenSpec на странице:** на `CHECKPOINT 1/2` не урезайте важный контекст искусственным потолком строк -- давайте ясное структурированное резюме буллетами (проблема -> первопричина -> план/правки по файлам с `file://` -> **риски и обратимость** `Low`/`Medium`/`High` -> фактические проверки `PASS`/`FAIL` с таймингами). Полные тексты OpenSpec и длинные диффы живут на `/pages/{id}`. Любую команду для ручного запуска человеком в TUI-чате выдавайте **одной строкой <= 72 символов без `\`** (если путь длинный -- положите команду в короткий скрипт `apply.sh` или используйте короткую команду `ctx ...`).
7. **Нижний блок ссылок и выбора:** в конце ответа делайте **двойной отступ** (две пустые строки, без `---`), затем плотный `>`-блок со ссылками `CTX Hub` (задача, чекпоинт, активные параллельные агенты) и, если нужен выбор, через пустую строку второй `>`-блок с вариантами построчно:

```markdown
Основной текст ответа.


> `<slug>` - http://127.0.0.1:8799/tasks/{id}
> `checkpoint 1` - http://127.0.0.1:8799/pages/{id}

> `[A]` Утвердить спецификацию и перейти к реализации
> `[E]` Внести правки в план
```

## Быстрая маршрутизация не-фичевых запросов

| Запрос пользователя | Первое действие |
| --- | --- |
| Поиск по спецификациям / решениям | `ctx agent pack "<запрос>" --limit 6` (без `--full`) или `ctx agent search "<запрос>"` |
| Диагностика тормозов / демона / OpenViking | `ctx agent ov status`, `ctx agent ov consistency`, `ctx agent audit`, `ctx daemon status` |
| Параллельные ветки / пересечения `owned_paths` | `ctx agent wave plan --dir .`, `ctx agent wave status --dir .`, `ctx agent brief --full` |
| Поиск мейнтейнера / передача задачи | `ctx agent maintainers resolve --capability <cap>`, `ctx agent handoff create` |
| Командный тикет / поручение в проекте | Прочитайте `./team-task-chat.md` (`ctx agent team-task`) |

## Карта шагов

- `./step-00-brownfield-discover.md` -- первичный сбор контекста: `ctx init`, `ctx doctor --brownfield`, `ctx agent discover`, `openspec/architecture.yaml`, компактный `AGENTS.md` (<= 150 строк), baseline-спеки и `CHECKPOINT`.
- `./step-01-brief-and-route.md` -- брифинг (`ctx agent brief --dir .`), multi-goal, маршрут (**Discovery** vs **One-Shot** vs **Full SDD**), `ctx agent start <slug> --why "..." [--capability <cap>] [--owned-path ...]`.
- `./step-oneshot.md` -- быстрый маршрут только для локальных правок с нулевым blast radius (`<= 2` C3-компонентов и вне `store`/`security`/`harness`; при сомнении -- `Full SDD`).
- `./step-02-spec.md` -- исследование (`pack`/`search`, `wave plan`, `maintainers resolve`), OpenSpec (RFC 2119, `GIVEN/WHEN/THEN`), `spec validate`, L0-веха 1/4, **CHECKPOINT 1**, `phase implement`.
- `./step-03-implement.md` -- TDD, запрет ослабления тестов, поэтапные отчеты + L0-веха 2/4, `ctx agent task`, `ctx agent check`, `ctx agent arch check`, `ctx agent log`.
- `./step-04-review.md` -- адверсариальное ревью (**Blind Hunter** по чистому diff + **Edge Case Hunter** по спеку и граничным случаям), `maintainers resolve`/`handoff create`, доказательный триаж (`file:line`), `## Review Triage Log` (`<= 5`), отчет + L0-веха 3/4.
- `./step-05-finalize-and-sync.md` -- `ctx agent spec audit`, `phase review`, **Suggested Review Order**, подробный **CHECKPOINT 2**, `ctx agent finish` (или `ctx agent close`) и `ctx agent sync`.

## Контекст, параллелизм и субагенты

- **Экономный контекст:** вызывайте `ctx agent pack "<запрос>" --limit 6` сначала **без `--full`**; запрашивайте `--full` или `spec get` только для 1-2 нужных документов. Используйте компактные `ctx agent brief --dir .` и `ctx agent page wait` (без `--full` по умолчанию).
- **Порог параллелизма и область записи:** запускайте параллельных субагентов/worktree только для независимых доменов с явными `--owned-path` и `--capability`; проверяйте пересечения через `ctx agent wave plan`. Каждая параллельная задача проходит свой отдельный `CHECKPOINT 2`.
- **Делегирование и изоляция:** каждый запуск субагента задает цель, точные файлы/C3-компоненты, что не трогать и сжатый формат отчета. Первый шаг воркера -- `ctx agent lease register`, по завершении -- `ctx agent lease release` (передача -- `ctx agent handoff create`). Изолируйте `t.TempDir()`, порты, БД и `CTX_HOME`/`HOME`. Перед завершением субагент фиксирует прогресс и переводит worktree в `phase=review`.

## Точка входа

- Для общих проектных тикетов используйте `./team-task-chat.md`.
- Если `CTX Daemon` указывает `Skill step: step-XX-...md` и пользователь просит продолжить -- прочитайте и выполните этот шаг. Иначе прочитайте полностью и выполните `./step-01-brief-and-route.md`.

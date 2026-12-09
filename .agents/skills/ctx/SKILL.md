---
name: ctx
description: Единый навык командной работы через CTX (ctx) в Codex, agy и pi-go: командные тикеты, брифинг, brownfield discovery, OpenSpec, реализация, адверсариальное ревью и синхронизация контекста. Использовать при старте интерактивной сессии, планировании/реализации/ревью задач и работе с тикетами; не использовать для одноразовых скриптовых запросов с фиксированным форматом вывода и read-only субагентов.
---

# CTX: Пошаговый рабочий цикл (agy, codex, pi-go)

**Цель:** провести задачу от идеи до проверенного, отрецензированного, заархивированного коммита с обновлением общего контекста (`CTX Hub` + OpenViking) и соблюдением policy-ворот `CTX Daemon`.

## Критические инварианты

1. **Step-File Architecture (JIT):** читайте текущий `./step-XX-...md` целиком перед действиями; **NEVER** не загружайте несколько `step-*.md` одновременно.
2. **Policy-ворота:** **NEVER** не обходите `CTX Daemon` и ворота утверждения; используйте только `ctx agent ...` (полный справочник команд и диагностики: `./references/cli-and-ops.md` или `ctx agent <cmd> --help`).
3. **Двухзонный контракт:** после `CHECKPOINT 1` `proposal.md` и `specs/<cap>/spec.md` заморожены (правка только с согласия человека -> `spec validate` -> `spec repin`). `design.md` (`Spec Change Log`, `Review Triage Log`) и `tasks.md` -- рабочий инженерный слой.
4. **Протокол CHECKPOINT (Single Source of Truth):** на каждом `CHECKPOINT` останавливайтесь и ждите явного ответа человека. При доступном `CTX Hub` опубликуйте страницу (`ctx agent checkpoint create --stage <plan|review> --dir <wt> --change <slug>` или `ctx agent page create`), сразу запустите фоновый `ctx agent page wait --id <uuid> --timeout 2h` (`WaitMsBeforeAsync: 500`, `IsDaemon: false`) и завершите ход -- клик "Утвердить" в Web UI автоматически разбудит агента для перехода к следующему шагу (не более 1-2 параллельных `page wait`; устаревшие страницы закрывайте через `ctx agent page close`).
5. **Progressive Disclosure на чекпоинтах:** при доступном `CTX Hub` держите сообщение в чате компактным (<= 15-20 строк): цель, **Risk/Blast Radius & Reversibility** (`Low`/`Medium`/`High`), **исключения и открытые допущения**, 1 строка проверок (`PASS/FAIL`). Полный пакет живет на `/pages/{id}`.
6. **Нижний блок ссылок и выбора:** в конце ответа делайте **двойной отступ** (две пустые строки, без `---`), затем отдельный плотный `>`-блок только с релевантными ссылками `CTX Hub` (включая все активные задачи параллельных агентов) и, если есть выбор/действие, через пустую строку второй `>`-блок с вариантами построчно:

```markdown
Основной текст ответа.


> `slug-1` · http://127.0.0.1:8799/tasks/{id}
> `checkpoint 1` · http://127.0.0.1:8799/pages/{id}

> `[A]` Утвердить спецификацию и перейти к реализации
> `[E]` Внести правки в план
```

## Карта шагов

- `./step-00-brownfield-discover.md` -- Brownfield Context Discovery (`ctx agent discover`, `openspec/architecture.yaml`, micro-block `AGENTS.md` <= 150 строк, baseline-спеки + `CHECKPOINT`).
- `./step-01-brief-and-route.md` -- брифинг (`ctx agent brief`), multi-goal, маршрут (**Discovery** vs **One-Shot** vs **Full SDD**), `ctx agent start <slug> --why "..."` (`--why` обязателен).
- `./step-oneshot.md` -- быстрый маршрут только для правок с нулевым blast radius.
- `./step-02-spec.md` -- исследование, OpenSpec (RFC 2119, negative/failure `Scenario:`, таблица `Scenario -> Test`), `spec validate`, **CHECKPOINT 1**, `phase implement`.
- `./step-03-implement.md` -- Red-First TDD, Assertion Lockdown (не ослаблять существующие ассерты и не использовать `t.Skip` ради зеленого теста), `ctx agent task`, `ctx agent check`, `ctx agent arch check`, `ctx agent log`.
- `./step-04-review.md` -- адверсариальное ревью (**Blind Hunter** + **Edge Case Hunter** с аудитом diff тестов и mutation check), доказательный триаж (`file:line` для нетривиального `reject`), `## Review Triage Log` (`<= 5`).
- `./step-05-finalize-and-sync.md` -- **Suggested Review Order**, **CHECKPOINT 2** (с явной обратимостью `[A]` vs `[K]`), `ctx agent finish`, актуализация `AGENTS.md`/`architecture.yaml` и `ctx agent sync`.

## Контекст, параллелизм и субагенты

- **JIT Context Budget:** вызывайте `ctx agent pack "<запрос>" --limit 6` сначала **без `--full`**; запрашивайте `--full` или `spec get` только для 1-2 нужных документов. Не дампите длинные логи тестов в контекст -- используйте L0-сводки `ctx agent check` и выносите широкий поиск/ревью в read-only субагенты.
- **Порог параллелизма:** запускайте параллельных субагентов/worktree только для независимых доменов; для тесно связанных правок работайте в одном контексте.
- **Bounded Worker Brief:** каждый запуск субагента должен задавать: (1) одну цель, (2) точные файлы/worktree, (3) что не трогать, (4) сжатый формат отчёта.
- **Изоляция и персистентность:** параллельные прогоны обязаны изолировать `t.TempDir()`, порты, БД и `CTX_HOME`/`HOME`. Перед завершением субагент фиксирует прогресс (`tasks.md`, `ctx agent log`, коммит) и переводит worktree в `phase=review`; финальный `merge-sync`, проверки и merge в `main` выполняет оркестратор.
- **Гигиена OpenSpec:** не удаляйте шаблонный `openspec/changes/<slug>/specs/<slug>/spec.md` после `phase implement` (удаляйте строго в `phase=spec` до CHECKPOINT 1).

## Точка входа

- Для общих проектных тикетов используйте `./team-task-chat.md` (`ctx agent team-task`).
- Если `CTX Daemon` указывает `Skill step: step-XX-...md` и пользователь просит продолжить -- прочитайте и выполните этот шаг. Иначе прочитайте полностью и выполните `./step-01-brief-and-route.md`.

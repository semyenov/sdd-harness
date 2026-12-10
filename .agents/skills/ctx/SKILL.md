---
name: ctx
description: Единый навык командной работы через CTX (ctx) в Codex, agy и pi-go: командные тикеты, брифинг, brownfield discovery, OpenSpec, реализация, адверсариальное ревью и синхронизация контекста. Использовать при старте интерактивной сессии, планировании/реализации/ревью задач и работе с тикетами; не использовать для одноразовых скриптовых запросов с фиксированным форматом вывода и read-only субагентов.
---

# CTX: Пошаговый рабочий цикл (agy, codex, pi-go)

**Цель:** провести задачу от идеи до проверенного, отрецензированного, заархивированного коммита с обновлением общего контекста (`CTX Hub` + OpenViking) и соблюдением policy-ворот `CTX Daemon`.

## Жёсткие правила

1. **Step-File Architecture (JIT):** читайте текущий `./step-XX-...md` целиком перед действиями; **NEVER** не загружайте несколько `step-*.md` одновременно.
2. **Policy-ворота и Tamper-Proof Oversight (`<25 ms`):** **NEVER** не обходите `CTX Daemon` и ворота утверждения; используйте только `ctx agent ...` (справочник: `./references/cli-and-ops.md` или `ctx agent <cmd> --help`). `ctx hook` механически блокирует запись в `.agents/skills/ctx/`, `~/.config/ctx/credentials.json`, `openspec/architecture.yaml` без разрешения, а также shell-обфускацию (`base64 | sh`, `eval $()`).
3. **Двухзонный контракт:** после `CHECKPOINT 1` `proposal.md` и `specs/<cap>/spec.md` заморожены по SHA-256 (правка только с согласия человека -> `spec validate` -> `spec repin`). `design.md` (`Spec Change Log`, `Review Triage Log`), `tasks.md` и машиночитаемый `tasks.json` + `progress.jsonl` -- рабочий инженерный слой.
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

- `./step-00-brownfield-discover.md` -- Brownfield Context Discovery (`ctx agent discover` с Go AST-графом символов, `openspec/architecture.yaml`, компактный `AGENTS.md` <= 150 строк / <= 1500 токенов, baseline-спеки + `CHECKPOINT`).
- `./step-01-brief-and-route.md` -- брифинг (`ctx agent brief`), multi-goal, маршрут (**Discovery** vs **One-Shot** vs **Full SDD**), `ctx agent start <slug> --why "..."` (`--why` обязателен).
- `./step-oneshot.md` -- быстрый маршрут только для локальных правок (`<= 2` C3-компонентов и вне `store`/`security`/`harness`; при превышении — авто-эскалация в `Full SDD`).
- `./step-02-spec.md` -- исследование, OpenSpec (RFC 2119, negative `Scenario:`, опционально `#### Invariant:` для PBT/fuzz, таблица `Scenario -> Test`), `spec validate`, **CHECKPOINT 1**, `phase implement`.
- `./step-03-implement.md` -- Red-First TDD, Anti-Test-Weakening Guard (запрет `t.Skip`, удаления тестов и ослабления ассертов), `ctx agent task`, `ctx agent check`, `ctx agent arch check` (C3 + C4 Fitness + бюджет `AGENTS.md`), `ctx agent log`.
- `./step-04-review.md` -- адверсариальное ревью (**Blind Hunter** на изолированном `BlindReviewBundle` без CoT/заметок исполнителя + **Edge Case Hunter** с аудитом diff тестов и PBT/fuzz), доказательный триаж (`file:line`), `## Review Triage Log` (`<= 5`).
- `./step-05-finalize-and-sync.md` -- **Suggested Review Order**, **CHECKPOINT 2** (с явной обратимостью `[A]` vs `[K]`), `ctx agent finish`, актуализация `AGENTS.md`/`architecture.yaml` и `ctx agent sync`.

## Контекст, параллелизм и субагенты

- **JIT Context Budget:** вызывайте `ctx agent pack "<запрос>" --limit 6` (U-shaped раскладка + pure-Go BM25 fallback при деградации OpenViking) сначала **без `--full`**; запрашивайте `--full` или `spec get` только для 1-2 нужных документов. Не дампите длинные логи тестов в контекст -- используйте L0-сводки `ctx agent check` и read-only субагенты.
- **Порог параллелизма и C3 Write-Scope:** запускайте параллельных субагентов/worktree только для независимых доменов с явным `AllowedWritePaths` и `FreezeContracts`; для тесно связанных правок работайте в одном контексте.
- **Bounded Worker Brief и MAST Typed Handoff:** каждый запуск субагента задаёт: (1) одну цель, (2) точные файлы/C3-компоненты, (3) что не трогать, (4) сжатый формат отчёта. Обязательный первый шаг каждого воркера -- регистрация в CTX Hub: `ctx agent lease register --task <SDD-XX> --role "<role>"`, а по завершении работы -- `ctx agent lease release`. Любой handoff между агентами обязан нести `EvidenceRef` (commit SHA / test output / diff) и укладываться в `maxHops <= 4`.
- **Изоляция и персистентность:** параллельные прогоны обязаны изолировать `t.TempDir()`, порты, БД и `CTX_HOME`/`HOME`. Перед завершением субагент фиксирует прогресс (`tasks.md`, `ctx agent log`, коммит) и переводит worktree в `phase=review`; финальный `merge-sync`, проверки и merge в `main` выполняет оркестратор.
- **Гигиена OpenSpec:** не удаляйте шаблонный `openspec/changes/<slug>/specs/<slug>/spec.md` после `phase implement` (удаляйте строго в `phase=spec` до CHECKPOINT 1).

## Точка входа

- Для общих проектных тикетов используйте `./team-task-chat.md` (`ctx agent team-task`).
- Если `CTX Daemon` указывает `Skill step: step-XX-...md` и пользователь просит продолжить -- прочитайте и выполните этот шаг. Иначе прочитайте полностью и выполните `./step-01-brief-and-route.md`.

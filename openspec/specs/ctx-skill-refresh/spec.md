# Возможность: ctx-skill-refresh

## Requirements

### Requirement: Полное покрытие справочника CLI `ctx agent`
Справочник навыка `.agents/skills/ctx/references/cli-and-ops.md` SHALL документировать все 28 команд верхнего уровня `ctx agent`, определенных в `cmd/ctx/agent_cmd.go` (`team-task`, `page`, `mail`, `log`, `propose`, `brief`, `start`, `phase`, `task`, `spec`, `pack`, `search`, `proposal`, `check`, `diff`, `finish`, `close`, `merge-sync`, `sync`, `lease`, `handoff`, `maintainers`, `audit`, `checkpoint`, `wave`, `ov`, `arch`, `discover`), а также их подкоманды, доступные агенту (`spec audit`, `arch init`, `ov status|consistency|skills`, `wave plan|status`, `maintainers list|resolve`, `handoff create|list|accept|complete|decline`).

#### Scenario: Агент обращается к справочнику за командами координации и диагностики
- **GIVEN** агент, читающий `.agents/skills/ctx/references/cli-and-ops.md`
- **WHEN** агенту нужно проверить пересечения параллельных волн, определить мейнтейнеров возможности, передать задачу, провести аудит каноничности OpenSpec или диагностировать OpenViking
- **THEN** справочник содержит точные подкоманды `ctx agent` (`wave plan|status`, `maintainers list|resolve`, `handoff create|list|accept|complete|decline`, `spec audit`, `ov status|consistency|skills`) и ключевые флаги координации `ctx agent start` (`--ticket`, `--wave`, `--owned-path`, `--depends-on`), не представляя операторские команды управления как доступные для вызова агентом.

#### Scenario: Операторские команды остаются отделенными
- **GIVEN** файл `.agents/skills/ctx/references/cli-and-ops.md`
- **WHEN** агент проверяет, какие команды ограничены только для операторов-людей
- **THEN** команды управления и администрирования (`ctx approve`, `ctx unlock`, `ctx ov reindex`, `ctx wave up|merge`, `ctx maintainers set|remove`) явно помечены как предназначенные только для человека.

### Requirement: Компактное прогрессивное раскрытие в `SKILL.md` и файлах шагов
Файл `.agents/skills/ctx/SKILL.md` SHALL оставаться кратким маршрутизатором (<= 100 строк) в соответствии с принципом прогрессивного раскрытия (Progressive Disclosure), делегируя синтаксис флагов в `references/cli-and-ops.md`, тогда как файлы шагов (`step-01`, `step-02`, `step-04`, `step-05`) SHALL ссылаться на обновленные команды рабочего процесса `ctx agent` (`brief --dir .` без `--json` по умолчанию, `wave plan`, `maintainers resolve`, `handoff create`, `spec audit`).

#### Scenario: Брифинг по умолчанию избегает раздувания контекста JSON-выводом
- **GIVEN** агент, следующий инструкциям `.agents/skills/ctx/step-01-brief-and-route.md`
- **WHEN** выполняется интерактивный брифинг сессии
- **THEN** шаг предписывает использовать текстовый вывод `ctx agent brief --dir .` по умолчанию вместо `--json`, чтобы избегать попадания объемных JSON-данных в контекст агента.

### Requirement: Покрытие тестами оценки навыка для обновленных возможностей `ctx agent`
Файл `.agents/skills/ctx/evals/evals.json` SHALL использовать `skill_name: "ctx"`, оставаться валидным JSON с наличием всех упоминаемых файлов фикстур и включать сценарии оценки, покрывающие координацию параллельных волн и передачи задач (handoff), а также диагностику OpenViking/OpenSpec (`ov consistency`, `spec audit`).

#### Scenario: Проверка целостности манифеста оценок
- **GIVEN** файл `.agents/skills/ctx/evals/evals.json`
- **WHEN** проверяется синтаксис JSON и пути к файлам в поле `files`
- **THEN** манифест разбирается без ошибок, имеет `skill_name == "ctx"`, сохраняет существующие сценарии оценки, и каждый файл, перечисленный в `evals[].files`, существует в каталоге `.agents/skills/ctx/`.

### Requirement: Непротиворечивый маршрутизатор навыка и таблица маршрутизации нефичевых запросов
Файл `.agents/skills/ctx/SKILL.md` SHALL укладываться в 85 строк, не содержать битых перекрестных ссылок и фантомных артефактов (таких как `tasks.json`, `progress.jsonl`, `BlindReviewBundle` или удаленные разделы), предоставлять краткую таблицу маршрутизации для нефичевых запросов (поиск знаний, диагностика, параллельные волны, передача задач и мейнтейнеры, командные задачи) и определять единый канонический формат `CHECKPOINT` и протокол ожидания SSE, на который ссылаются файлы шагов без копипастного дублирования.

#### Scenario: Отсутствие битых ссылок и пропущенных обязательных флагов CLI в файлах навыка
- **GIVEN** все Markdown-файлы в каталоге `.agents/skills/ctx/`
- **WHEN** проводится аудит внутренних перекрестных ссылок и вызовов `ctx agent start`
- **THEN** ни один файл не ссылается на удаленные разделы `SKILL.md` (`Scope Standard`, `Actionable, Logical, Testable`) или нереализованные артефакты (`tasks.json`, `BlindReviewBundle`)
- **AND** каждый пример `ctx agent start <slug>` включает `--why` (и упоминает `--capability`, где это применимо)

### Requirement: Покрытие операционных режимов отказа и обновленного агентского DX
Файлы `.agents/skills/ctx/references/cli-and-ops.md` и `step-01`..`step-05` SHALL документировать обновленные значения по умолчанию `ctx agent` (`start --capability`, компактный `brief` с `--full`, компактный `page wait` с `--full`, текстовый вывод по умолчанию для `maintainers list`, псевдонимы `--task`/`--task-id`) и явные процедуры восстановления для реальных операционных режимов отказа: переключение worktree в `phase=review` перед ожиданием `CHECKPOINT 2`, обработку `dirty main` во время `finish --merge` без потери работы пользователя и соблюдение правил read-only shell для `ctx hook` и `oversight_protected_path`.

#### Scenario: Руководство по восстановлению покрывает dirty main и блокировки oversight
- **GIVEN** агент, обращающийся к `step-05-finalize-and-sync.md` или `references/cli-and-ops.md`
- **WHEN** `ctx agent finish --merge` завершается ошибкой из-за незафиксированных изменений в `main` или `ctx hook` блокирует запись с причиной `oversight_protected_path`
- **THEN** инструкции явно запрещают скрытый сброс `main` или обход хуков и предоставляют безопасные шаги передачи оператору (`git stash` / `[K]` или пакет патчей)

### Requirement: Структурированный `team-task-chat.md` и расширенные сценарии оценки режимов отказа
Файл `.agents/skills/ctx/team-task-chat.md` SHALL структурировать инструкции в понятных разделах Markdown с сохранением всех существующих правил рабочего процесса, а `.agents/skills/ctx/evals/evals.json` SHALL включать сценарии и существующие файлы фикстур, покрывающие `start --capability`, `oversight_protected_path` и обработку `dirty main`.

#### Scenario: Все 11 сценариев оценки и фикстуры проходят валидацию без ошибок
- **GIVEN** файл `.agents/skills/ctx/evals/evals.json`
- **WHEN** он разбирается как JSON и проверяется относительно `.agents/skills/ctx/`
- **THEN** он содержит все прежние сценарии (`id: 1..8`) плюс новые сценарии режимов отказа (`id: 9, 10, 11`), и каждый указанный файл фикстуры существует

### Requirement: Явный протокол видимости работы для пользователя
Файлы `.agents/skills/ctx/SKILL.md` и `step-03`..`step-05` SHALL обеспечивать понятный протокол видимости работы, чтобы пользователь всегда мог наблюдать прогресс агента как в чате, так и в `CTX Hub`: ведение живого чеклиста шагов (если клиент это поддерживает), объявление переходов между фазами и фоновых операций краткими обновлениями в 1-2 строки (`[Шаг X/5]`, конкретные файлы и проверки со статусом PASS/FAIL), запись этапных L0-заметок через `ctx agent log --dir <wt>` в `/tasks/{id}` и отображение ссылок на активные задачи, контрольные точки и субагентов в нижнем блоке `>`.

#### Scenario: Пользователь видит структурированный прогресс на этапах реализации и ревью
- **GIVEN** агент, выполняющий `step-03-implement.md` и `step-04-review.md`
- **WHEN** завершается пакет задач, запускается фоновая верификация или выполняется переход к ревью
- **THEN** навык предписывает обновить живой чеклист, вывести фактический статус в 1-2 строки (этап, измененные файлы, PASS/FAIL проверок) и опубликовать этапную L0-заметку через `ctx agent log` в `/tasks/{id}` без спама по рутинным микрошагам

### Requirement: Self-Consistent Skill Router and Non-Feature Routing Table
`.agents/skills/ctx/SKILL.md` SHALL stay within 85 lines, contain zero dangling cross-references or phantom artifacts (such as `tasks.json`, `progress.jsonl`, `BlindReviewBundle`, or removed sections), provide a concise routing table for non-feature requests (knowledge search, diagnostics, parallel waves, handoff/maintainers, team tasks), and define the single canonical `CHECKPOINT` formatting and SSE wait protocol referenced by step files without copy-paste duplication.

#### Scenario: No dangling references or missing required CLI flags across skill files
- **GIVEN** all markdown files under `.agents/skills/ctx/`
- **WHEN** audited for internal cross-references and `ctx agent start` invocations
- **THEN** no file references removed `SKILL.md` sections (`Scope Standard`, `Actionable, Logical, Testable`) or unimplemented artifacts (`tasks.json`, `BlindReviewBundle`)
- **AND** every `ctx agent start <slug>` example includes `--why` (and mentions `--capability` where applicable)

### Requirement: Operational Failure Modes and Updated Agent DX Coverage
`.agents/skills/ctx/references/cli-and-ops.md` and `step-01`..`step-05` SHALL document updated `ctx agent` defaults (`start --capability`, compact `brief` with `--full`, compact `page wait` with `--full`, text default for `maintainers list`, `--task`/`--task-id` aliases) and explicit recovery procedures for real operational failure modes: switching worktree to `phase=review` before waiting on `CHECKPOINT 2`, handling `dirty main` during `finish --merge` without discarding user work, and respecting `ctx hook` read-only shell rules and `oversight_protected_path`.

#### Scenario: Recovery guidance covers dirty main and oversight blocks
- **GIVEN** an agent consulting `step-05-finalize-and-sync.md` or `references/cli-and-ops.md`
- **WHEN** `ctx agent finish --merge` fails due to uncommitted changes on `main` or `ctx hook` blocks a write with `oversight_protected_path`
- **THEN** the instructions explicitly forbid silently resetting `main` or bypassing hooks and provide safe operator handoff steps (`git stash` / `[K]` or patch bundle)

### Requirement: Structured `team-task-chat.md` and Expanded Failure-Mode Evals
`.agents/skills/ctx/team-task-chat.md` SHALL organize its instructions under clear Markdown sections while preserving all existing workflow rules, and `.agents/skills/ctx/evals/evals.json` SHALL include scenarios and existing fixture files covering `start --capability`, `oversight_protected_path`, and `dirty main` handling.

#### Scenario: All 11 eval scenarios and fixtures validate cleanly
- **GIVEN** `.agents/skills/ctx/evals/evals.json`
- **WHEN** parsed as JSON and checked against `.agents/skills/ctx/`
- **THEN** it contains all prior scenarios (`id: 1..8`) plus new failure-mode scenarios (`id: 9, 10, 11`), and every referenced fixture file exists

### Requirement: Explicit Work Visibility Protocol for the User
`.agents/skills/ctx/SKILL.md` and `step-03`..`step-05` SHALL enforce a clear work-visibility protocol so the user can always observe agent progress in both chat and `CTX Hub`: maintaining a live step checklist (when the client supports it), announcing phase transitions and background operations with concise 1-2 line updates (`[Шаг X/5]`, concrete files/checks with PASS/FAIL), recording milestone L0 notes via `ctx agent log --dir <wt>` in `/tasks/{id}`, and surfacing links to active tasks, checkpoints, and subagents in the bottom `>`-block.

#### Scenario: User sees structured progress during implementation and review
- **GIVEN** an agent executing `step-03-implement.md` and `step-04-review.md`
- **WHEN** completing a task batch, running background verification, or transitioning to review
- **THEN** the skill instructs updating the live checklist, emitting a 1-2 line factual status (stage, changed files, check PASS/FAIL), and posting a milestone L0 note via `ctx agent log` to `/tasks/{id}` without spamming routine micro-steps

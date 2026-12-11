---
owned_paths:
  - .agents/skills/ctx
---

# Proposal: Системный редизайн навыка CTX (v2)

## Why

Глубокий аудит всех 10 файлов `.agents/skills/ctx/` после реальной эксплуатации и последних улучшений CLI `ctx agent` выявил 7 системных проблем, снижающих надежность и эффективность агентов:
1. Внутренние противоречия и висячие ссылки (`tasks.json` / `progress.jsonl`, `BlindReviewBundle`, `Scope Standard в SKILL.md`, `критерии из SKILL.md`, отсутствие обязательного `--why` в `step-oneshot.md`).
2. Неотраженные новые возможности `ctx agent`: `start --capability <cap>`, быстрый компактный `brief` (`--full`), компактный `page wait` (`--full`), текстовый `maintainers list`, алиасы `--task`/`--task-id`, чистый `pack` без шумовых `team_decision`.
3. Отсутствие критичных операционных failure modes: перевод worktree в `phase=review` перед ожиданием `CHECKPOINT 2` (чтобы Stop hook не зацикливал `golangci-lint`), безопасная работа с `dirty main` при `finish --merge` (`git stash` или `[K]`), памятка по ограничениям shell в `phase=spec` и `oversight_protected_path`.
4. Трехкратное дублирование 15-строчного блока оформления `CHECKPOINT` в `SKILL.md`, `step-00`, `step-02`, `step-05`.
5. Отсутствие быстрой таблицы маршрутизации не-фичевых запросов в `SKILL.md` (поиск, диагностика, параллельные волны, передача задач).
6. Сплошная «стена текста» без заголовков в `team-task-chat.md`.
7. Отсутствие eval-сценариев на реальные сбои (`start --capability`, `oversight_protected_path`, `dirty main` при `finish --merge`).
8. Недостаточная видимость хода работы для пользователя: нет единого стандарта «прозрачного прогресса» (индикатор этапа `[Шаг X/5]`, живой чеклист шагов, 1-2 строки отчета при переходе между этапами, обязательные L0-заметки в `/tasks/{id}` на ключевых вехах, явное сообщение о фоновых задачах и фактических проверках с таймингами).

## What Changes

- **`.agents/skills/ctx/SKILL.md` (<= 85 строк):**
  - Убрать фантомные ссылки (`tasks.json`, `BlindReviewBundle`), оставить точное описание фактического цикла.
  - Добавить компактную таблицу быстрой маршрутизации не-фичевых запросов (5 строк).
  - Вынести единый канонический шаблон `CHECKPOINT` (SSE-цикл, `page close`, двойной отступ, `>`-блоки) как единственный источник истины.
  - Добавить правило **Видимость и прозрачность работы** (живой чеклист/индикатор этапа, 1-2 строки телеметрии на переходах, L0-заметки `ctx agent log` в `/tasks/{id}` на вехах, явный статус фоновых операций и фактических проверок).
  - Обновить правила старта (`start --capability`) и перевода в `phase=review` перед ожиданием `CHECKPOINT 2`.
- **`.agents/skills/ctx/references/cli-and-ops.md`:**
  - Документировать `start --capability|--cap`, `brief --full`, `page wait --full`, текстовый `maintainers list` и унифицированные алиасы `--task`/`--task-id`.
  - Добавить компактный блок **Памятка по `ctx hook` и failure modes** (одиночные read-only команды в `phase=spec`, `oversight_protected_path` -> HALT + патч для оператора, `dirty main` при `finish --merge`, `phase=review` перед `CHECKPOINT 2`).
- **`step-00`, `step-01`, `step-02`, `step-03`, `step-04`, `step-05`, `step-oneshot`:**
  - Устранить все висячие ссылки (встроить критерии готовности спека прямо в `step-02`, критерий Multi-Goal прямо в `step-01`), добавить обязательный `--why` и `--capability` в `step-01`/`step-oneshot`.
  - Убрать копипасту шаблона `CHECKPOINT` (оставить ссылки на канонический формат в `SKILL.md` + дельту конкретного шага).
  - В `step-03` / `step-04` явно закрепить `ctx agent phase review --dir <wt>` перед ожиданием `CHECKPOINT 2`.
  - В `step-05` добавить ветку восстановления для `dirty main` при `finish --merge`.
- **`.agents/skills/ctx/team-task-chat.md`:** структурировать по секциям (`## Принцип`, `## Чтение и открытие`, `## Изменения (update actions)`, `## Согласование и пересмотр`) без потери ни одного правила.
- **`.agents/skills/ctx/evals/evals.json` + 3 новые фикстуры (`id: 9, 10, 11`):** добавить сценарии на `start --capability`, `oversight_protected_path` и `dirty main` при `finish --merge`.

## Boundaries & Constraints

- **Always:**
  - Сохранять строгий Progressive Disclosure (`SKILL.md` <= 85 строк, один уровень вглубь, без выдуманных флагов).
  - Не терять ни одного бизнес-правила из `team-task-chat.md` и существующих eval-сценариев (`id: 1..8`).
  - Использовать обычную клавиатурную пунктуацию.
- **Ask First:**
  - Запись в `.agents/skills/ctx/` защищена `tamper-proof oversight` (`ctx hook`) — не обходить защиту; подготовить готовый комплект файлов в `openspec/changes/ctx-skill-v2-redesign/bundle/` и одну команду для применения оператором.
- **Never:**
  - Не менять Go-код `cmd/` или `internal/`.
  - Не ослаблять существующие evals или ворота `CTX Daemon`.

## Non-Goals

- Изменение CLI-бинарника `ctx`, сервера `ctx-serve` или политик `ctx hook`.

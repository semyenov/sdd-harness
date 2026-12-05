# Предложение: Пошаговая step-file архитектура навыка sdd-harness и маршрутизация шагов из harnessd

## Why

Сейчас весь процесс работы с `sdd-harness` описан в одном монолитном файле `.agents/skills/sdd-harness/SKILL.md`. При длинных сессиях LLM склонна пропускать отдельные правила (например, перечитывание спецификации с диска после правок пользователя, независимое адверсариальное ревью, обратную синхронизацию спецификации через `ctx spec repin` или финальный `ctx sync` после слияния в `main`). Пошаговая микрофайловая архитектура (по образцу `bmad-quick-dev`) с Just-In-Time загрузкой только текущего шага и детерминированной подсказкой целевого файла шага из `harnessd` делает процесс устойчивым, коротким для контекстного окна и одинаково воспроизводимым в `agy`, `codex` и `pi-go`.

## What Changes

- **Пошаговая структура навыка `.agents/skills/sdd-harness/`**:
  - `SKILL.md` становится тонким роутером: определяет стандарты Ready-for-Development и Scope (одна цельная цель), правила JIT-загрузки шагов, границы безопасности/governance и справочник команд `ctx`/MCP.
  - `step-01-brief-and-route.md`: автоматический брифинг (задачи, связанные worktree, `.context/brief.md`, `control-plane`), проверка multi-goal (`[S]`/`[K]`), роутинг по текущей фазе или создание новой задачи через `ctx start`.
  - `step-02-spec.md`: исследование кодовой базы, заполнение `openspec/changes/<slug>/`, самопроверка по стандарту Ready-for-Development, `ctx spec validate`, **CHECKPOINT 1 (`[A]`/`[E]`)** с перечитыванием файлов с диска и переходом через `ctx worktree phase implement --dir <wt> --spec <slug>`.
  - `step-03-implement.md`: последовательная реализация по `tasks.md`, прогон проверок, явная ветка при осознанном расхождении реализации со спеком (правка `openspec/changes/<slug>/` -> `ctx spec validate` -> подтверждение человека -> `ctx spec repin`).
  - `step-04-review.md`: независимое адверсариальное ревью двумя параллельными ревьюерами (**Blind Hunter** и **Edge Case Hunter**, с fallback-файлами при отсутствии субагентов), детерминированный триаж (`intent_gap`, `bad_spec`, `patch`, `defer`, `reject`), лимит циклов (`<= 5`), `ctx spec repin` при спековых правках и фиксация `defer` (в том числе через `sdd_propose_note`).
  - `step-05-finalize-and-sync.md`: построение **Suggested Review Order** (кликабельные `path:line` по смысловым блокам), **CHECKPOINT 2 (`[A]`/`[E]`/`[K]`)**, `ctx spec archive`, точный коммит, слияние в `main` по согласованию, обязательный `ctx sync` и обновление `.context/` (`ctx worktree sync`).
- **Детерминированная подсказка активного файла шага в `harnessd`**:
  - `deriveWorkflowStepFile(sess, activeChanges, openTasksCount, localSpec)` в `internal/harness/engine.go` вычисляет точный микрофайл навыка (`step-01-brief-and-route.md` .. `step-05-finalize-and-sync.md`) из наблюдаемого состояния сессии.
  - `buildGuidanceBlock` и компактный якорь `BeforeTurn` включают `step=<file>` в пределах существующего бюджета `<= 1800` байт, чтобы любой клиент сразу загружал нужный шаг.

## Non-Goals

- Изменение форматов OpenSpec, REST API `control-plane`, `cmd/harness-hook` или правил `PolicyEngine`.
- Замена или ослабление обязательных человеческих подтверждений и fail-closed хуков `harnessd`.

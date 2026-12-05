# Проектирование: Пошаговая step-file архитектура навыка sdd-harness и маршрутизация из harnessd

## Архитектура

### 1. Детерминированный выбор файла шага в `harnessd` (`internal/harness/engine.go`)

Добавляется чистая функция `deriveWorkflowStepFile(sess *SessionBinding, activeChanges []string, openTasksCount int, localSpec localSpecState) string`:
- `phase == review`: `step-01-brief-and-route.md`
- `phase == spec`:
  - `len(activeChanges) == 0`: `step-01-brief-and-route.md`
  - `len(activeChanges) == 1`: `step-02-spec.md`
  - `len(activeChanges) > 1`: `step-01-brief-and-route.md` (неоднозначность требует выбора задачи)
- `phase == implement`:
  - `localSpec.Changed`: `step-03-implement.md` (ветка обратной синхронизации спецификации и `ctx spec repin`)
  - `openTasksCount > 0`: `step-03-implement.md`
  - `openTasksCount == 0 && sess.SpecSlug != ""`: `step-04-review.md` (проверка и адверсариальное ревью перед `step-05-finalize-and-sync.md`)
  - иначе: `step-03-implement.md`
- По умолчанию: `step-01-brief-and-route.md`.

`buildGuidanceBlock` включает `Skill step: <file>` рядом с `Next step:` (строго сохраняя лимит `<= 1800` байт), а компактный якорь на повторном `BeforeTurn` включает `step=<file>`.

### 2. Микрофайловая структура навыка `.agents/skills/sdd-harness/`

Все файлы хранятся внутри `.agents/skills/sdd-harness/` и автоматически доступны во всех трех клиентах (`agy`, `codex`, `pi-go`) через симлинки из `make install-local` и копируются целиком в `deploy/docker/Dockerfile.agent-host`:
- `SKILL.md` — роутер, стандарты Ready-for-Development и Scope, правила JIT-загрузки (читать один шаг за раз, останавливаться на чекпоинтах), границы безопасности и компактный справочник CLI `ctx`/MCP/диагностики.
- `step-01-brief-and-route.md` — read-only брифинг, распознавание намерения/продолжения, проверка multi-goal (`[S]`/`[K]`), запуск `ctx start` и перенаправление на нужный шаг.
- `step-02-spec.md` — исследование кода, написание OpenSpec-артефактов, самопроверка, `ctx spec validate`, `CHECKPOINT 1 ([A] | [E])` с обязательным перечитыванием файлов с диска и переходом `ctx worktree phase implement --dir <wt> --spec <slug>`.
- `step-03-implement.md` — фиксация `baseline_commit`, реализация задач из `tasks.md`, проверки и явная процедура обратной синхронизации спецификации (`LOCAL SPEC CHANGED` -> правка `openspec/changes/<slug>/` -> `ctx spec validate` -> подтверждение человека -> `ctx spec repin`).
- `step-04-review.md` — построение diff от `baseline_commit`, параллельный запуск Blind Hunter и Edge Case Hunter (или fallback-промпты без субагентов), дедупликация и триаж (`intent_gap`, `bad_spec`, `patch`, `defer`, `reject`), лимит циклов `<= 5`, `ctx spec repin` при изменении спека, предложение отложенных находок через `sdd_propose_note`.
- `step-05-finalize-and-sync.md` — построение `Suggested Review Order`, `CHECKPOINT 2 ([A] | [E] | [K])`, `ctx spec archive`, коммит точных путей, слияние в `main` по подтверждению, обязательный `ctx sync` и обновление `.context/` (`ctx worktree sync`).

## Стратегия верификации

- Модульные тесты `internal/harness/harness_test.go` на выбор `Skill step:` для `spec` (0, 1 и >1 изменений), `implement` (открытые задачи, все задачи закрыты, `LOCAL SPEC CHANGED`), `review` и компактного якоря `BeforeTurn`, а также контроль бюджета `<= 1800` байт.
- Полный прогон `make check` и `go test -race -count=1 ./cmd/harness-hook/...`.
- Проверка живого вывода `harness-hook` и доступности всех `step-*.md` через симлинки клиентов и Docker-образ.

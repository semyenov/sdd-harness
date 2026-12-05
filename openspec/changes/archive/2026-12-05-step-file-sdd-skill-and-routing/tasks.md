# Задачи: Пошаговая step-file архитектура навыка sdd-harness и маршрутизация из harnessd

## Фаза 1: Маршрутизация шагов в harnessd

- [x] **1.1 Добавить `deriveWorkflowStepFile` и вывод `Skill step:` в `internal/harness/engine.go`**
  - Включить `Skill step: <file>` в `buildGuidanceBlock` (в пределах 1800 байт) и `step=<file>` в компактный якорь `BeforeTurn`.
- [x] **1.2 Добавить модульные тесты маршрутизации шагов в `internal/harness/harness_test.go`**
  - Проверить все ветки (`spec` без/с 1/с >1 изменениями, `implement` с открытыми задачами, без открытых задач, с `LOCAL SPEC CHANGED`, `review`, компактный якорь).

## Фаза 2: Пошаговый навык `.agents/skills/sdd-harness/`

- [x] **2.1 Переписать `.agents/skills/sdd-harness/SKILL.md` как тонкий роутер и стандарты**
  - Зафиксировать JIT-правила загрузки шагов, стандарты Ready-for-Development и Scope, границы безопасности/governance и справочник `ctx`/MCP/диагностики.
- [x] **2.2 Создать микрофайлы `step-01-brief-and-route.md` .. `step-05-finalize-and-sync.md`**
  - Описать полные шаги от брифинга и multi-goal до CHECKPOINT 1, реализации с обратной синхронизацией спека (`ctx spec repin`), адверсариального ревью (Blind Hunter + Edge Case Hunter) и финализации (Suggested Review Order, CHECKPOINT 2, archive, merge, `ctx sync`).

## Фаза 3: Верификация, пересборка и публикация

- [x] **3.1 Прогнать `make check` и `go test -race -count=1 ./cmd/harness-hook/...`**
- [x] **3.2 Архивировать OpenSpec, закоммитить в `main`, выполнить `make install-local`, `make up-full-fast` и `ctx sync`**

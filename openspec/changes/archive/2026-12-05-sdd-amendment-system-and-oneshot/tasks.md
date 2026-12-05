# Задачи: Система правок BMAD/SDD и маршрут One-Shot

## Фаза 1: Шаблон OpenSpec и тесты

- [x] **1.1 Обновить `ScaffoldOpenSpecChange` в `internal/ctxclient/openspec_workflow.go`**
  - Добавить `## Boundaries & Constraints` (`Always`/`Ask First`/`Never`) в `proposal.md` и `## Code Map`, `## Spec Change Log`, `## Review Triage Log` в `design.md` с сохранением совместимости с `IsScaffoldPlaceholder`.
- [x] **1.2 Добавить модульный тест нового каркаса в `internal/ctxclient/workflow_test.go`**

## Фаза 2: Пошаговый навык `.agents/skills/sdd-harness/`

- [x] **2.1 Создать `.agents/skills/sdd-harness/step-oneshot.md`**
- [x] **2.2 Обновить `SKILL.md` и `step-01`..`step-05` двухзонной системой правок, `KEEP`, `Spec Change Log`, `Review Triage Log` и проверкой call sites**

## Фаза 3: Верификация и публикация

- [x] **3.1 Выполнить `make check` и `go test -race -count=1 ./cmd/harness-hook/...`**
- [x] **3.2 Архивировать OpenSpec, закоммитить в `main`, выполнить `make install-local`, `make up-full-fast` и `ctx sync`**

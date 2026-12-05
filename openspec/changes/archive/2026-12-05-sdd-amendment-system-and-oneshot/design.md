# Проектирование: Система правок BMAD/SDD и маршрут One-Shot

## Архитектура

1. **`internal/ctxclient/openspec_workflow.go` (`ScaffoldOpenSpecChange`)**:
   - `proposal.md` сохраняет `- Add capability ...` и `- Changes outside the ...` (для `IsScaffoldPlaceholder`) и дополняется разделом `## Boundaries & Constraints` с тремя уровнями: `**Always:**`, `**Ask First:**`, `**Never:**`.
   - `design.md` сохраняет `Describe component boundaries, contracts, and persistence for ...` (для `IsScaffoldPlaceholder`) и дополняется разделами `## Code Map`, `## Spec Change Log` и `## Review Triage Log`.
   - Формат `tasks.md` и `specs/<cap>/spec.md` сохраняет полную совместимость с `openspec.ValidateChange` и `ParseTasks`.
2. **`.agents/skills/sdd-harness/`**:
   - `step-oneshot.md`: явные критерии zero blast radius, реализация, независимый Blind Hunter (категории `patch`/`defer`/`reject`, эскалация на полный SDD при нетривиальном дефекте), `ctx check`, коммит, `ctx sync`.
   - `SKILL.md`: описывает двухзонную модель контракта (human-owned contract vs engineer-editable layer), EARS/RFC 2119/GIVEN-WHEN-THEN формулировки и карту шагов с `step-oneshot.md`.
   - `step-01-brief-and-route.md`: добавляет явный выбор маршрута (`One-Shot` vs `Full SDD`) после уточнения намерения и проверки multi-goal.
   - `step-02-spec.md`: добавляет заполнение `Always`/`Ask First`/`Never`, `Code Map`, ограничение на компактность ядра спека и кросс-проверку `specs/*/spec.md <-> tasks.md <-> Verification`.
   - `step-03-implement.md`: добавляет остановку при срабатывании триггера `Ask First` и четкое разделение инженерной правки (`design.md` + `Spec Change Log`) и правки контракта (`proposal.md` / `specs/*/spec.md` -> `LOCAL SPEC CHANGED` -> `ctx spec repin`).
   - `step-04-review.md`: добавляет правило чтения реальных call sites до выставления severity, запись `## Review Triage Log`, извлечение `KEEP`-инструкций и чтение/дополнение `## Spec Change Log` на `bad_spec`, а также верификацию `defer` по коду перед отправкой через `ctx proposal create`.
   - `step-05-finalize-and-sync.md`: включает сводку `Spec Change Log`, `Review Triage Log` и рекомендацию follow-up review в `CHECKPOINT 2`.

## Стратегия верификации

- Модульный тест в `internal/ctxclient/workflow_test.go`, проверяющий, что `ScaffoldOpenSpecChange` генерирует `## Boundaries & Constraints` (`Always`/`Ask First`/`Never`), `## Code Map`, `## Spec Change Log` и `## Review Triage Log`, проходит `openspec.ValidateChange` и распознается `IsScaffoldPlaceholder`.
- Полный прогон `make check` и `go test -race -count=1 ./cmd/harness-hook/...`.

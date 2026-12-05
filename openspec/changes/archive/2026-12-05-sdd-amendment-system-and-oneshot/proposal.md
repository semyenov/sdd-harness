# Предложение: Система правок BMAD/SDD, границы Always/Ask First/Never и маршрут One-Shot

## Why

Анализ системы внесения правок BMAD и современных SDD-фреймворков (OpenSpec, GitHub Spec Kit, Kiro, Tessl) показывает три ключевые практики, которых еще не хватало в нашем `sdd-harness`:
1. Четкое разделение **контракта человека** (`Intent`, трехуровневые границы `Always` / `Ask First` / `Never`, `specs/*/spec.md`) и **инженерного слоя** (`design.md`, `Code Map`, `tasks.md`, append-only `## Spec Change Log` + `## Review Triage Log`).
2. Дисциплинированный цикл правок на ревью: проверка реальных call sites до выставления severity, извлечение `KEEP`-инструкций перед переработкой на `bad_spec`, запрет наслоения костылей вместо уточнения спека и верификация `defer`-находок по реальному коду.
3. Легкий маршрут **`one-shot`** для тривиальных правок с нулевым blast radius, чтобы не создавать лишнюю бюрократию на мелких исправлениях, сохраняя при этом независимое ревью (Blind Hunter) и `ctx sync`.

## What Changes

- **Обновление шаблона `ctxclient.ScaffoldOpenSpecChange` (`internal/ctxclient/openspec_workflow.go`)**:
  - В `proposal.md` добавляется раздел `## Boundaries & Constraints` (`Always`, `Ask First`, `Never`) с сохранением совместимости с `IsScaffoldPlaceholder`.
  - В `design.md` добавляются разделы `## Code Map`, `## Spec Change Log` (append-only: триггер, правка, избегаемое плохое состояние, `KEEP`) и `## Review Triage Log`.
- **Усиление пошагового навыка `.agents/skills/sdd-harness/`**:
  - Новый файл `step-oneshot.md`: быстрый маршрут для правок с нулевым blast radius (реализация -> Blind Hunter -> `ctx check` -> коммит -> `ctx sync`, с эскалацией в полный SDD при неочевидном риске).
  - Обновление `SKILL.md` и `step-01`..`step-05`: двухзонная модель контракта, правила `Always`/`Ask First`/`Never`, кросс-проверка покрытия сценариев задачами (`analyze` из Spec Kit), чтение реальных call sites до оценки severity, `Spec Change Log` + `KEEP` + `Review Triage Log` на `step-04-review.md` и отражение этих журналов на `CHECKPOINT 2`.

## Non-Goals

- Ослабление существующей проверки `IsScaffoldPlaceholder`, `openspec.ValidateChange` или fail-closed правил `harnessd`.
- Изменение REST API `control-plane` или `cmd/harness-hook`.

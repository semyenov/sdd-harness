---
wave: 1
depends_on: []
owned_paths:
  - .agents/skills/sdd-harness/SKILL.md
  - .agents/skills/sdd-harness/step-01-brief-and-route.md
  - .agents/skills/sdd-harness/step-02-spec.md
  - .agents/skills/sdd-harness/step-03-implement.md
  - .agents/skills/sdd-harness/step-04-review.md
  - .agents/skills/sdd-harness/step-05-finalize-and-sync.md
  - .agents/skills/sdd-verify/SKILL.md
  - .agents/skills/openspec-workflow/SKILL.md
---
# Proposal: Обновление и оптимизация проектных навыков CTX (improve-ctx-skills)

## Why

Проектные навыки в `.agents/skills/` (`sdd-harness`, `sdd-verify`, `openspec-workflow`) отстали от фактического состояния системы после недавних релизов:
1. В текстах все еще используются устаревшие названия (`SDD Harness`, `control-plane`, `harnessd`), хотя продукт перешел на бренд **CTX / CTX Hub / CTX Daemon (`ctx daemon`) / CTX Hook (`ctx hook`)**.
2. В `sdd-verify/SKILL.md` осталась несуществующая команда проверки `go list ... ./cmd/harness-hook` (бинарники давно объединены в `cmd/ctx` и `cmd/ctx-serve`, а C3/stdlib-границы проверяются через `ctx agent arch check`).
3. В `sdd-harness/SKILL.md` и `step-01..05` не описаны новые возможности и практические правила из последних итераций:
   - межсессионный `consult` между параллельными агентами одного разработчика (`ctx agent mail send --to-worktree / --to-session`, `reply`, `list`, лимит anti-ping-pong `4` хода -> `409 Conflict`, двухрежимная доставка `working` vs `idle`);
   - проверка C4/C3-границ `ctx agent arch check --dir <wt>` и синхронизация архитектуры `ctx repo sync` (для `/architecture` SVG-диаграмм);
   - диагностика системных уведомлений `ctx notify test` и безопасная пересборка `ctx apply`;
   - критические операционные правила (не удалять шаблонный `specs/<slug>/spec.md` после `phase implement`, держать не более 1–2 параллельных `ctx agent page wait`, передавать `--body` inline в `ctx agent propose`, переводить worktree субагента в `phase=review` после проверок).
4. `sdd-harness/SKILL.md` разросся до 17.5 KB за счет повторяющихся формулировок, что тратит контекст на каждом старте сессии.

## What Changes

1. **`.agents/skills/sdd-harness/SKILL.md`:**
   - Сократить и структурировать справочник (~20–30% компактнее без потери правил), перевести пользовательскую терминологию на `CTX` / `CTX Hub` / `CTX Daemon`.
   - Добавить новые команды: `ctx agent arch check`, `ctx agent mail send --to-worktree/--to-session`, `ctx agent mail reply`, `ctx agent mail list`, `ctx repo sync`, `ctx notify test`, `ctx apply`.
   - Добавить блок практических инвариантов параллельной работы и субагентов (не удалять scaffold `spec.md` после `phase implement`, лимит 1–2 параллельных `page wait`, `--body` inline, `phase=review` перед завершением субагента).
2. **`.agents/skills/sdd-harness/step-01..05`:**
   - Синхронизировать терминологию (`CTX` / `CTX Hub` / `CTX Daemon`) и встроить `ctx agent arch check --dir <wt>` в `step-03-implement.md` / `step-04-review.md`, `ctx agent mail send --to-worktree/--to-session` в координацию и `ctx repo sync` / `ctx apply` в `step-05-finalize-and-sync.md`.
3. **`.agents/skills/sdd-verify/SKILL.md` и `.agents/skills/openspec-workflow/SKILL.md`:**
   - Убрать устаревший `cmd/harness-hook` -> заменить на `ctx agent arch check --dir .` (проверка C3 и `stdlib_only` для `internal/hookwire`, `internal/adapters`, `embed`).
   - Обновить команды на `ctx agent spec validate`, `ctx agent finish`, добавить `.ctx/` в список запрещенных к коммиту каталогов, выровнять терминологию `CTX` / `CTX Hub`.

## Boundaries & Constraints

- **Always:** Сохранять имена `name: sdd-harness`, `name: sdd-verify`, `name: openspec-workflow` в YAML frontmatter и имена файлов `step-01-brief-and-route.md`..`step-05-finalize-and-sync.md` (на них завязаны тесты и `engine_guidance.go`).
- **Never:** Не менять Go-код, не удалять evals, не добавлять декоративные символы.

---
owned_paths:
  - internal/contextpack/pack.go
  - internal/contextpack/pack_test.go
---

# Proposal: Устранение шума от безусловного подмеса `team_decision` в `ctx agent pack`

## Why

В `internal/contextpack/pack.go` шаг 2 (`team_decision`) выполняется до поиска по `query` (шаг 4: Postgres FTS + OpenViking semantic) и безусловно добавляет до 3 первых активных `teamDecisions` со счетом `50.0` (выше FTS/semantic). Из-за этого на любой запрос `ctx agent pack "<запрос>" --limit 6` 50–60% слотов и ~20 КБ контекста занимают одни и те же нерелевантные решения (например, решения про GitHub Pages при запросе про PostgreSQL/River). При этом релевантные `ZoneTeam` решения уже корректно находятся через FTS и semantic поиск в шаге 4.

## What Changes

- Изменить `contextpack.Assemble` в `internal/contextpack/pack.go`:
  - Вычислять `query` до этапа `team_decision`.
  - Если `query != ""`, **не** подмешивать `teamDecisions` безусловно до поиска (релевантные `ZoneTeam` материалы попадают в пакет через гибридный поиск FTS + semantic в шаге 4).
  - Если `query == ""` (запрос без поисковой строки — например, обзор по `TaskID`/`SpecSlug` или пустой запрос), сохранить прежнее поведение: при `includeTeam == true` добавлять до 3 активных `teamDecisions`.
- Добавить автоматические тесты в `internal/contextpack/pack_test.go`, проверяющие оба сценария (`query != ""` без шума от нерелевантных `team_decision`, и `query == ""` с сохранением fallback-подмеса `team_decision`).

## Boundaries & Constraints

- **Always:**
  - Сохранять обратную совместимость для запросов без `query` (`query == ""` + `includeTeam == true`).
  - Не трогать `internal/contextpack/pack_arch_l1.go` (пересечение с веткой `canonical-urls-and-c2-c3-spec-links`).
- **Ask First:**
  - Изменение алгоритма RRF или скоринга FTS/semantic сверх фильтрации безусловного подмеса `team_decision`.
- **Never:**
  - Не удалять существующие тесты `internal/contextpack/` и не ослаблять их проверки.

## Non-Goals

- Изменение `ctx agent search`, OpenViking индексов или схемы БД.

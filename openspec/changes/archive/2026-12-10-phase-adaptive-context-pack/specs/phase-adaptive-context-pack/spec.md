# Capability: phase-adaptive-context-pack

## ADDED Requirements

### Requirement: Фазово-адаптивное ранжирование и маркеры свежести в Context Pack
`internal/contextpack` SHALL поддерживать фазово-адаптивное ранжирование кандидатов (`spec`, `implement`, `review`), path-scoped бустинг по `pathScopes` и расчёт маркера свежести (`fresh`, `aging`, `stale`).

#### Scenario: В фазе implement приоритет получают файлы внутри pathScope
- **GIVEN** кандидаты из разных пакетов и `phase="implement"`, `pathScopes=["internal/api/"]`
- **WHEN** вызывается `FilterAndRankCandidates`
- **THEN** кандидаты внутри `internal/api/` ранжируются выше нерелевантных пакетов

#### Scenario: Маркер свежести классифицирует свежие и устаревшие материалы
- **GIVEN** материалы с `UpdatedAt` 2 дня, 14 дней и 45 дней назад
- **WHEN** вызывается `ClassifyFreshness`
- **THEN** возвращаются соответственно `fresh`, `aging` и `stale`

# Design: phase-adaptive-context-pack (SDD-23)

- `internal/contextpack/phase_scope.go`:
  - `ClassifyFreshness(updatedAt, now time.Time) string` (`fresh`, `aging`, `stale`).
  - `ScoreForPhaseAndScope(item PackCandidate, phase string, pathScopes []string) float64`:
    - в `spec`: буст для `spec` / `decision` (+0.3);
    - в `implement`: буст для совпадения с `pathScopes` (+0.4) и `ast_symbol` (+0.2);
    - в `review`: буст для `spec` (+0.3) и `test` (+0.2).
  - `FilterAndRankCandidates(items []PackCandidate, phase string, pathScopes []string, now time.Time) []RankedCandidate`.
- Обратная совместимость: при пустом `phase` и `pathScopes` поведение не меняется.

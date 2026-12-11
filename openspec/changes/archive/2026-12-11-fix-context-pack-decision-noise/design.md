# Design: Устранение шума от безусловного подмеса `team_decision`

## Architecture

В `internal/contextpack/pack.go` (`Assemble`):
1. `query` определяется до шага 2 (`query := strings.TrimSpace(req.Query)`, с fallback на `out.Spec.Slug + " " + out.Spec.Title` если `query == "" && out.Spec != nil`).
2. Шаг 2 (`if includeTeam && query == ""`) добавляет до 3 `teamDecisions` только когда поисковый запрос отсутствует.
3. Когда `query != ""`, `ZoneTeam` решения участвуют в шаге 4 (параллельный Postgres FTS + OpenViking semantic + RRF) наравне с `ZoneConfirmed` и попадают в пакет только при реальной релевантности запросу.

## Code Map

- `internal/contextpack/pack.go` — перенос вычисления `query` выше шага 2 и условие `if includeTeam && query == ""`.
- `internal/contextpack/pack_test.go` — unit-тесты на отсутствие нерелевантных `team_decision` при `query != ""` и сохранение подмеса при `query == ""`.

## Verification Strategy

- `go test -race ./internal/contextpack/...`
- `ctx agent spec validate --dir <wt> --change fix-context-pack-decision-noise`
- `ctx agent arch check --dir <wt>`

## Spec Change Log

## Review Triage Log

- 2026-12-11: self-review (`pack.go` + `pack_test.go`, `go test -race ./internal/contextpack/...` PASS): `intent_gap=0, bad_spec=0, patch=0, defer=0, reject=0`, `addressed_findings=none`.

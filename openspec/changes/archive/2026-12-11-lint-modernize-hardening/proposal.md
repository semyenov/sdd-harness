---
owned_paths:
  - cmd/ctx/apply_test.go
  - internal/harness/engine_race_test.go
  - internal/harness/policy_shell.go
---

# Proposal: Устранение 8 замечаний golangci-lint (modernize) после слияния релизного hardening

## Why

После слияния 4 предрелизных изменений в `main` (`70cd761`) полный прогон `go test -race ./...` прошел полностью, но `golangci-lint` (`modernize`) сообщил о 8 стилистических замечаниях Go 1.26 (`strings.Cut`, `sync.WaitGroup.Go`, `range` по `int`, `slices.ContainsFunc`) в `cmd/ctx/apply_test.go`, `internal/harness/engine_race_test.go` и `internal/harness/policy_shell.go`. Без их закрытия `make check` и CI lint не проходят перед релизом `v0.5.0`.

## What Changes

- `cmd/ctx/apply_test.go:223`: заменить `strings.Index` + срез на `strings.Cut`.
- `internal/harness/engine_race_test.go:84,110,137`: заменить `wg.Add(1); go func() { defer wg.Done(); ... }()` на `wg.Go(func() { ... })`.
- `internal/harness/policy_shell.go:94,132,457,472`: заменить `for i := 0; i < len(tokens); i++` на `for i, tok := range tokens` и 3 цикла поиска чувствительного токена на `slices.ContainsFunc(..., isSensitiveShellToken)`.

## Boundaries & Constraints

- **Always:** сохранять 100% эквивалентную семантику проверок безопасности и тестов.
- **Ask First:** если потребуется менять правила `.golangci.yml` или поведение policy.
- **Never:** не отключать линтер через `//nolint` и не ослаблять тесты.

## Non-Goals

- Изменение функциональной логики `policy_shell.go` или добавление новых фич.

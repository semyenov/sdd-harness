# Proposal: fix-harness-readonly-shell-policy

## Why

В `internal/harness/policy_shell.go` (`isReadOnlyShellCommand`) и `internal/harness/policy.go` (`PolicyEngine.Evaluate`) регулярные выражения `reMutatingCmd` и `reLeaseMutatingExtra` применяются к сырой строке shell-команды до quote-aware разбиения на сегменты и токенизации. Из-за этого безопасные read-only команды поиска и анализа (например, `grep "git commit" internal/harness/policy.go`, `rg "mkdir" internal/`, `grep "mv " file.go`, `git log --grep="touch"`, `grep " > " file.go`) ложно блокируются в фазах `phase=spec` и `phase=review`.

Утвержденное командное предложение: `9d999c44-968b-491d-88e9-61479f2e0476` («Устранение ложных срабатываний shell-политики хуков на read-only командах»).

## What Changes

- `internal/harness/policy_shell.go`: убрать предварительную проверку сырой строки через `reMutatingCmd` и `reLeaseMutatingExtra` из `isReadOnlyShellCommand`, полагаясь на уже существующий fail-closed конвейер quote-aware разбиения (`splitReadOnlyShellSegments`), токенизации (`tokenizeReadOnlySegment`) и строгого allowlist сегментов и аргументов (`isReadOnlySegmentTokens`), при сохранении fail-closed проверок `reDestructiveCmd` и `reCredReadCmd`.
- `internal/harness/policy.go`: в `PolicyEngine.Evaluate` для фаз `PhaseReview` и `PhaseSpec` не отклонять команду по `reMutatingCmd`, если `isReadOnlyShellCommand(cmdText)` подтвердил, что команда является строго read-only.
- Автоматизированные unit-тесты в `internal/harness/` для позитивных read-only сценариев (включая кавычки, пайплайны и упоминания мутирующих слов в аргументах) и негативных сценариев (реальные мутации, склейки с мутацией, подстановки команд, перенаправления в файл, незакрытые кавычки, чтение секретов).

## Boundaries & Constraints

- Чистый Go 1.26+, единый `go.mod`, без новых внешних зависимостей.
- Сохраняется архитектура двух бинарников (`cmd/ctx`, `cmd/ctx-serve`) и бюджет `<25 ms` для `ctx hook`.
- Все существующие fail-closed защитные барьеры (`detectShellObfuscation`, `checkProtectedPathShellMutation`, `reDestructiveCmd`, `reCredReadCmd`, `reGovernanceBypassCmd`, `reInteractiveTTYCmd`) остаются активными без ослабления.
- Изменение затрагивает только `internal/harness` (компонент C3 `harness-engine` в `openspec/architecture.yaml`) и не меняет wire-протокол `internal/hookwire`, REST API или схему БД.

## Non-Goals

- Расширение списка разрешенных read-only утилит за пределы текущего allowlist в `isReadOnlySegmentTokens`.
- Изменение правил `detectShellObfuscation`, `checkProtectedPathShellMutation`, `reDestructiveCmd` или `reCredReadCmd`.
- Изменение логики `oversight.go` или `policy_paths.go` вне классификации `isReadOnlyShellCommand` и фазовых проверок `PolicyEngine.Evaluate`.

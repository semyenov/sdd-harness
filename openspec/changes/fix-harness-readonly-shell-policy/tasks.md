# Tasks: fix-harness-readonly-shell-policy

## 1. Обновление классификации read-only shell-команд и PolicyEngine

- [x] 1.1 В `internal/harness/policy_shell.go` убрать предварительную проверку `reMutatingCmd` и `reLeaseMutatingExtra` по сырой строке из `isReadOnlyShellCommand`, оставив fail-closed проверки `reDestructiveCmd`, `reCredReadCmd` и quote-aware конвейер `splitReadOnlyShellSegments` -> `tokenizeReadOnlySegment` -> `isReadOnlySegmentTokens`.
- [x] 1.2 В `internal/harness/policy.go` обновить проверки `PhaseReview` и `PhaseSpec` в `PolicyEngine.Evaluate`, чтобы команды, подтвержденные `isReadOnlyShellCommand(cmdText)`, не отклонялись по `reMutatingCmd`.

## 2. Герметичные автоматизированные тесты

- [x] 2.1 Добавить unit-тесты в `internal/harness/policy_shell_test.go` (или существующий `policy_fail_closed_test.go`), покрывающие все позитивные и негативные сценарии спецификации без обращения к хостовому `~/.ctx` и `.worktrees/`.

## 3. Верификация

- [x] 3.1 Выполнить `go test -race ./internal/harness/...`.
- [x] 3.2 Выполнить `make check` и `ctx agent arch check --dir .`.

## Scenario -> Test Mapping

| Scenario | Test Function | File |
| --- | --- | --- |
| Read-only поиск с упоминанием мутирующих команд в аргументах разрешен в spec и review | `TestReadOnlyShellPolicyAllowsSearchWithMutatingLiterals` | `internal/harness/policy_shell_test.go` |
| Пайплайн read-only команд с безопасным перенаправлением разрешен | `TestReadOnlyShellPolicyAllowsSafePipelineAndRedirects` | `internal/harness/policy_shell_test.go` |
| Реальные мутирующие команды и смешанные цепочки блокируются в spec и review | `TestReadOnlyShellPolicyBlocksMutatingAndChainedCommands` | `internal/harness/policy_shell_test.go` |
| Подстановки команд, произвольные перенаправления и незакрытые кавычки отклоняются fail-closed | `TestReadOnlyShellPolicyRejectsSubstitutionsRedirectsAndUnclosedQuotes` | `internal/harness/policy_shell_test.go` |
| Деструктивные команды и чтение учетных данных остаются заблокированными | `TestReadOnlyShellPolicyPreservesDestructiveAndCredGuards` | `internal/harness/policy_shell_test.go` |

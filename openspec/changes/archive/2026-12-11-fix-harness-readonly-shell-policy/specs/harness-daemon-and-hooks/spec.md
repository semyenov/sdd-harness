# Delta Spec: harness-daemon-and-hooks

## ADDED Requirements

### Requirement: Quote-aware классификация read-only shell-команд в фазах spec и review

Функция `isReadOnlyShellCommand` в `internal/harness` MUST классифицировать shell-команду через quote-aware разбиение на сегменты (`splitReadOnlyShellSegments`), токенизацию (`tokenizeReadOnlySegment`) и проверку каждого сегмента по строгому allowlist (`isReadOnlySegmentTokens`) без предварительного отклонения сырой строки регулярными выражениями `reMutatingCmd` или `reLeaseMutatingExtra`. При этом `isReadOnlyShellCommand` MUST сохранять fail-closed отклонение для пустых команд, ANSI-C quoting (`$'`), деструктивных шаблонов (`reDestructiveCmd`), чтения учетных данных (`reCredReadCmd`), подстановок команд (`` `...` ``, `$(...)`), subshell `(...)`, произвольных перенаправлений вывода (кроме `2>&1`, `>/dev/null`, `2>/dev/null`) и незакрытых кавычек. В методе `PolicyEngine.Evaluate` для фаз `spec` и `review` проверка `reMutatingCmd` MUST NOT отклонять shell-команду, если `isReadOnlyShellCommand(cmdText)` возвращает `true` и пройдены проверки `detectShellObfuscation`, `checkProtectedPathShellMutation`, `reDestructiveCmd`, `reCredReadCmd`, `reGovernanceBypassCmd` и `reInteractiveTTYCmd`.

#### Scenario: Read-only поиск с упоминанием мутирующих команд в аргументах разрешен в spec и review
- **GIVEN** активная SDD-сессия в фазе `spec` или `review`
- **WHEN** агент вызывает shell-инструмент с командой `grep -n "git commit" internal/harness/policy.go`, `rg "mkdir" internal/` или `git log --grep="touch" -n 5`
- **THEN** `isReadOnlyShellCommand` возвращает `true` и `PolicyEngine.Evaluate` возвращает `DecisionAllow`

#### Scenario: Пайплайн read-only команд с безопасным перенаправлением разрешен
- **GIVEN** активная SDD-сессия в фазе `review`
- **WHEN** агент вызывает shell-инструмент с командой `grep -rn "mv " internal/ 2>/dev/null | head -n 20`
- **THEN** `isReadOnlyShellCommand` возвращает `true` и `PolicyEngine.Evaluate` возвращает `DecisionAllow`

#### Scenario: Реальные мутирующие команды и смешанные цепочки блокируются в spec и review
- **GIVEN** активная SDD-сессия в фазе `spec` или `review`
- **WHEN** агент вызывает shell-инструмент с командой `rm tmp.txt`, `git commit -m "wip"` или `grep "foo" a.go && rm b.go`
- **THEN** `isReadOnlyShellCommand` возвращает `false` и `PolicyEngine.Evaluate` возвращает `DecisionDeny` с причиной блокировки мутирующей команды

#### Scenario: Подстановки команд, произвольные перенаправления и незакрытые кавычки отклоняются fail-closed
- **GIVEN** активная SDD-сессия в фазе `spec` или `review`
- **WHEN** агент вызывает shell-инструмент с командой `grep "mv" a.go > out.txt`, `grep "$(touch x)" a.go` или `grep "mv a.go`
- **THEN** `isReadOnlyShellCommand` возвращает `false` (fail-closed) и `PolicyEngine.Evaluate` отклоняет мутирующую команду

#### Scenario: Деструктивные команды и чтение учетных данных остаются заблокированными
- **GIVEN** активная SDD-сессия в фазе `spec` или `review`
- **WHEN** агент вызывает shell-инструмент с командой `grep "SECRET" .env` или `rm -rf ./tmp`
- **THEN** `isReadOnlyShellCommand` возвращает `false` и `PolicyEngine.Evaluate` возвращает `DecisionDeny` по правилам `reCredReadCmd` / `reDestructiveCmd`

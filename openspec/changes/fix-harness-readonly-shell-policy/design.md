# Design: fix-harness-readonly-shell-policy

## 1. Архитектурный контекст и C3-границы

Изменение локализовано в пакете `internal/harness` (C3-компонент движка политик локального демона `ctx daemon` в `openspec/architecture.yaml`). Внешние контракты (`internal/hookwire`, Huma v2 REST API, MCP, PostgreSQL, OpenViking) не изменяются. Граница OpenViking AGPL-3.0 не затрагивается.

## 2. Корневая причина ложных срабатываний

1. В `internal/harness/policy_shell.go` функция `isReadOnlyShellCommand(cmd string)` выполняет:
   - `reDestructiveCmd.MatchString(trimmed) || reCredReadCmd.MatchString(trimmed)`
   - `cleanedForRegex := stripSafeShellRedirects(trimmed)`
   - `reMutatingCmd.MatchString(cleanedForRegex) || reLeaseMutatingExtra.MatchString(cleanedForRegex)`
   - и только после этого вызывает `splitReadOnlyShellSegments` -> `tokenizeReadOnlySegment` -> `isReadOnlySegmentTokens`.
   Поскольку `reMutatingCmd` и `reLeaseMutatingExtra` сканируют сырую строку без учета кавычек, любое упоминание слов `rm`, `mv`, `cp`, `mkdir`, `touch`, `git commit`, ` > ` внутри аргументов `grep`/`rg`/`git log --grep=...` немедленно возвращает `false`.
2. В `internal/harness/policy.go` метод `PolicyEngine.Evaluate` на строках 254-266 проверяет `!pureCtxAgent && in.Phase == PhaseReview|PhaseSpec && reMutatingCmd.MatchString(cmdText)` напрямую по сырой строке `cmdText`, игнорируя результат `isReadOnlyShellCommand(cmdText)`.

## 3. Проектное решение

### 3.1. `isReadOnlyShellCommand` (`internal/harness/policy_shell.go`)

- Сохранить fail-closed проверки на пустую строку, ANSI-C quoting (`$'`), `reDestructiveCmd` и `reCredReadCmd`.
- Удалить предварительную проверку `reMutatingCmd` и `reLeaseMutatingExtra` по сырой строке из `isReadOnlyShellCommand`.
- Передать `trimmed` напрямую в `splitReadOnlyShellSegments(trimmed)`, затем каждый сегмент в `tokenizeReadOnlySegment(seg)` и `isReadOnlySegmentTokens(tokens)`.
- Безопасность сохраняется на уровне парсера и allowlist:
  - `splitReadOnlyShellSegments` отклоняет подстановки команд (`` `...` ``, `$(...)`), subshell `(...)`, входные перенаправления `<`, фоновый запуск `&`, незакрытые кавычки и любые выходные перенаправления кроме `2>&1`, `>/dev/null`, `2>/dev/null` в границах токенов.
  - `isReadOnlySegmentTokens` допускает только явный allowlist read-only команд без `/` в имени бинарника и без `VAR=val` префиксов, с проверкой опасных флагов (`find -delete/-exec`, `rg --pre`, `sort -o/--output`, `git` только read-only подкоманды без `--output`, `go` только `version/list/doc/env` без `-w/-u`, `docker` только read-only подкоманды).
  - Любой нераспознанный синтаксис или команда вне allowlist возвращает `false` (fail-closed).

### 3.2. `PolicyEngine.Evaluate` (`internal/harness/policy.go`)

- Сохранить порядок предварительных fail-closed проверок для shell-инструментов:
  1. `detectShellObfuscation(cmdText)`
  2. `checkProtectedPathShellMutation(cmdText, in.AllowArchitectureEdit)`
  3. `reDestructiveCmd.MatchString(cmdText)`
  4. `reCredReadCmd.MatchString(cmdText)`
  5. `reGovernanceBypassCmd.MatchString(cmdText)`
  6. `reInteractiveTTYCmd.MatchString(cmdText)`
- Для фазовых проверок `PhaseReview` и `PhaseSpec` вычислить `readOnlyShell := isReadOnlyShellCommand(cmdText)` и проверять:
  - `!pureCtxAgent && !readOnlyShell && in.Phase == contracts.PhaseReview && reMutatingCmd.MatchString(cmdText)`
  - `!pureCtxAgent && !readOnlyShell && in.Phase == contracts.PhaseSpec && reMutatingCmd.MatchString(cmdText)`

## 4. Границы безопасности и обработка ошибок

- При ошибке парсинга (незакрытая кавычка, экранирование в конце строки, пустой сегмент при `;`) `splitReadOnlyShellSegments` и `tokenizeReadOnlySegment` возвращают `ok=false`, поэтому `isReadOnlyShellCommand` возвращает `false` (fail-closed) и `reMutatingCmd` продолжает блокировать команду.
- Смешанные команды (например, `grep "foo" a.go && rm b.go`, `rg "mkdir" . | tee out.txt`, `grep "mv" a.go > out.txt`, `grep $(touch x) a.go`) отклоняются `isReadOnlyShellCommand` (`false`), после чего блокируются в `PhaseSpec` и `PhaseReview`.
- Производительность: удаление двух regex-проходов по сырой строке в `isReadOnlyShellCommand` дополнительно сокращает время обработки `PreToolUse` в рамках бюджета `<25 ms`.

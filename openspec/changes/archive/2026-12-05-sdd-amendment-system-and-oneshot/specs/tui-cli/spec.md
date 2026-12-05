# Возможность: tui-cli

## ADDED Requirements

### Requirement: Структурированный каркас границ и журналов правок в ScaffoldOpenSpecChange
`ctxclient.ScaffoldOpenSpecChange` SHALL генерировать в `proposal.md` раздел `## Boundaries & Constraints` с тремя уровнями (`Always`, `Ask First`, `Never`), а в `design.md` -- разделы `## Code Map`, `## Spec Change Log` (append-only журнал инженерных правок с `KEEP`-инструкциями) и `## Review Triage Log`, сохраняя валидность OpenSpec и распознавание нетронутого шаблона функцией `IsScaffoldPlaceholder`.

#### Scenario: Новый каркас OpenSpec содержит границы и журналы правок и проходит валидацию
- **GIVEN** пустой репозиторий без активных изменений
- **WHEN** вызывается `ctxclient.ScaffoldOpenSpecChange(repo, "demo", "demo", "Demo", "Why")`
- **THEN** `proposal.md` содержит `## Boundaries & Constraints` (`Always`, `Ask First`, `Never`), `design.md` содержит `## Code Map`, `## Spec Change Log` и `## Review Triage Log`, `openspec.ValidateChange` возвращает `0` ошибок, а `IsScaffoldPlaceholder` возвращает `true`

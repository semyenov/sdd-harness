# Capability: openspec-governance

## ADDED Requirements

### Requirement: Проверка импорта корневого пакета модуля и wildcard-паттерна ./... в C3 фитнес-функции

Функция `checkGoC3Boundaries` (`internal/openspec/arch_fitness.go`) MUST проверять правило `allowed_imports` не только для подпакетов вида `<modPath>/...`, но и для прямого импорта корневого пакета самого Go-модуля (`imp == modPath`, например компонента `embed` с `packages: ["."]`). Функция `componentMatchesPkg` MUST сопоставлять wildcard-паттерн `./...` (`base == "."`) как с корневым пакетом `"."`, так и с любым непустым относительным подпакетом модуля.

#### Scenario: checkGoC3Boundaries фиксирует запрещенный импорт корневого пакета модуля
- **GIVEN** Go-модуль `example.com/demo` с корневым пакетом `.` (компонент `root`) и пакетом `internal/worker` (компонент `worker`, у которого `allowed_imports` не включает `root`), причем `internal/worker` импортирует `"example.com/demo"`
- **WHEN** выполняется `openspec.CheckArchitecture(ctx, repoRoot)`
- **THEN** отчет возвращает `C3Status == "failed"` и нарушение `Rule == "forbidden_import"` для компонента `worker` с `ForbiddenImport == "."`

#### Scenario: componentMatchesPkg сопоставляет паттерн ./... с корнем и подпакетами модуля
- **GIVEN** компонент `C3Component` с `Packages: []string{"./..."}`
- **WHEN** вызывается `componentMatchesPkg` для относительных путей `"."`, `"cmd/ctx"` и `"internal/openspec"`
- **THEN** функция возвращает `true` для всех трех путей и `false` для пустой строки `""`

### Requirement: Строгая валидация границ слов WHEN/THEN и пропуск code fences в proposal.md

Функция `ValidateSpecMarkdown` (`internal/openspec/openspec.go`) MUST проверять наличие условий `WHEN` и `THEN` в теле каждого `#### Scenario:` по границам слов (`\bWHEN\b` и `\bTHEN\b`, без учета регистра), отклоняя ложные совпадения подстрок внутри других слов (например `WHENEVER` или `AUTHENTICATE`). Функция `proposalAllowsNewCapability` MUST отслеживать и пропускать fenced code blocks (` ``` ` и `~~~`), чтобы пример директивы `new_capability: true` внутри блока кода в `proposal.md` не отключал проверку `canonical_capabilities`.

#### Scenario: ValidateSpecMarkdown отклоняет сценарий с подстроками WHENEVER и AUTHENTICATE вместо WHEN и THEN
- **GIVEN** спецификация с требованием `### Requirement:` (содержащим глагол `SHALL`) и сценарием `#### Scenario: False positive check`, тело которого содержит только слова `WHENEVER` и `AUTHENTICATE` без отдельных слов `WHEN` и `THEN`
- **WHEN** выполняется `openspec.ValidateSpecMarkdown`
- **THEN** валидатор возвращает ошибку, сообщающую о необходимости условий `WHEN` и `THEN` в сценарии

#### Scenario: proposalAllowsNewCapability игнорирует new_capability: true внутри fenced code block
- **GIVEN** `openspec/config.yaml` с `canonical_capabilities: [openspec-governance]` и изменение `openspec/changes/demo/` с неканонической дельтой `specs/custom-cap/spec.md`, в чьем `proposal.md` строка `new_capability: true` встречается только внутри fenced code block
- **WHEN** выполняется `openspec.ValidateChange(repoRoot, "demo")`
- **THEN** `proposalAllowsNewCapability` возвращает `false` и `ValidateChange` отклоняет неканоническую возможность `custom-cap`

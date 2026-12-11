# Спецификация: эскалация из One-Shot в OpenSpec

## Назначение

Обеспечить детерминированную автоматическую эскалацию задачи из режима One-Shot в полноценный OpenSpec-цикл при затрагивании критических путей репозитория или превышении допустимого числа затронутых верхнеуровневых пакетов.

## ADDED Requirements

### Requirement: Эскалация при затрагивании критических путей

Система MUST возвращать `Escalate: true` и `Reason: "oneshot_critical_path"`, если хотя бы один из затронутых путей относится к критическим каталогам `internal/store/`, `internal/store/migrations/`, `internal/security/` или `internal/harness/` (с учётом границ сегментов пути).

#### Scenario: Затронут критический путь internal/store или migrations
- GIVEN список затронутых путей `["internal/store/migrations/001_init.sql"]` и `maxComponents = 2`
- WHEN вызывается `CheckOneShotEscalation`
- THEN результат содержит `Escalate: true` и `Reason: "oneshot_critical_path"`

#### Scenario: Затронут критический путь internal/security или internal/harness
- GIVEN список затронутых путей `["internal/security/redact.go"]` и `maxComponents = 2`
- WHEN вызывается `CheckOneShotEscalation`
- THEN результат содержит `Escalate: true` и `Reason: "oneshot_critical_path"`

#### Scenario: Схожий префикс вне критического каталога не вызывает ложной эскалации
- GIVEN список затронутых путей `["internal/harness2/helper.go"]` и `maxComponents = 2`
- WHEN вызывается `CheckOneShotEscalation`
- THEN результат содержит `Escalate: false` и пустой `Reason`

### Requirement: Эскалация при превышении числа верхнеуровневых пакетов

Система MUST подсчитывать уникальные верхнеуровневые пакеты вида `cmd/<x>` и `internal/<x>` и возвращать `Escalate: true` с `Reason: "oneshot_scope_exceeded"`, если их число строго превышает `maxComponents` (при `maxComponents <= 0` используется значение по умолчанию `2`).

#### Scenario: Превышение порога верхнеуровневых пакетов по умолчанию
- GIVEN список затронутых путей `["cmd/ctx/main.go", "internal/cli/run.go", "internal/render/page.go"]` и `maxComponents = 0`
- WHEN вызывается `CheckOneShotEscalation`
- THEN результат содержит `Escalate: true`, `Reason: "oneshot_scope_exceeded"` и `MaxComponents: 2`

#### Scenario: Превышение пользовательского порога верхнеуровневых пакетов
- GIVEN список затронутых путей `["internal/cli/a.go", "internal/render/b.go"]` и `maxComponents = 1`
- WHEN вызывается `CheckOneShotEscalation`
- THEN результат содержит `Escalate: true` и `Reason: "oneshot_scope_exceeded"`

### Requirement: Отсутствие эскалации в пределах допустимого скоупа

Система MUST возвращать `Escalate: false` и пустой `Reason`, если ни один критический путь не затронут и число уникальных верхнеуровневых пакетов не превышает `maxComponents`.

#### Scenario: Изменения в пределах допустимого числа пакетов без критических путей
- GIVEN список затронутых путей `["cmd/ctx/main.go", "internal/cli/run.go", "internal/cli/flags.go", "README.md"]` и `maxComponents = 2`
- WHEN вызывается `CheckOneShotEscalation`
- THEN результат содержит `Escalate: false` и пустой `Reason`

#### Scenario: Пустой список затронутых путей
- GIVEN пустой список затронутых путей и `maxComponents = 2`
- WHEN вызывается `CheckOneShotEscalation`
- THEN результат содержит `Escalate: false` и пустой `Reason`

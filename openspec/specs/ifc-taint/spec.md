# Спецификация: гейт возможностей IFC taint

## Назначение

Обеспечить fail-closed защиту от indirect prompt injection через IFC taint-теги и capability-ворота в fast-path `ctx hook` (`<25 ms`) для сессий, получивших недоверенные данные из внешних коннекторов (`owa`, `achat`, `confluence`, `pr_comment` и др.).

## ADDED Requirements

### Requirement: Совместимость при отсутствии taint-состояния

Система MUST не блокировать вызовы инструментов по правилу IFC, если `Taint` равен `nil` или `Taint.Tainted` равен `false`.

#### Scenario: Вызов без taint-состояния разрешён
- GIVEN `PolicyEngine` в фазе `implement` с `Taint: nil`
- WHEN агент вызывает `write_file` для `internal/harness/example.go`
- THEN `PolicyEngine.Evaluate` не блокирует вызов по IFC и возвращает `DecisionAllow`

### Requirement: Блокировка side-effect инструментов в tainted-сессии без endorsement

Когда `Taint != nil`, `Taint.Tainted == true` и `Taint.Endorsed == false`, система MUST блокировать любые side-effect инструменты (запись/редактирование/удаление файлов, shell-команды, внешние публикации и неизвестные не-read-only инструменты) с `DecisionDeny`, статусом `ifc_taint_blocked` и понятным сообщением на русском языке, требующим явного подтверждения человека (`Endorsed: true`).

#### Scenario: Запись файла заблокирована в tainted-сессии без endorsement
- GIVEN `PolicyEngine` в фазе `implement` с `Taint: &SessionTaintState{Tainted: true, Sources: ["owa", "confluence"], Endorsed: false}`
- WHEN агент вызывает `write_file` для `internal/harness/example.go`
- THEN `EvaluateIFCCapabilityGate` и `PolicyEngine.Evaluate` возвращают `DecisionDeny` со статусом `ifc_taint_blocked` и причиной на русском языке с упоминанием подтверждения человека

#### Scenario: Shell-команда и внешняя публикация заблокированы в tainted-сессии без endorsement
- GIVEN `PolicyEngine` в фазе `implement` с `Taint: &SessionTaintState{Tainted: true, Sources: ["pr_comment"], Endorsed: false}`
- WHEN агент вызывает `run_command` или внешний инструмент публикации `post_pr_comment`
- THEN `EvaluateIFCCapabilityGate` и `PolicyEngine.Evaluate` возвращают `DecisionDeny` со статусом `ifc_taint_blocked` и причиной на русском языке

### Requirement: Разрешение read-only инструментов в tainted-сессии

Когда `Taint != nil`, `Taint.Tainted == true` и `Taint.Endorsed == false`, система MUST оставлять строго read-only инструменты разрешёнными.

#### Scenario: Read-only инструмент разрешён в tainted-сессии
- GIVEN `PolicyEngine` в фазе `implement` с `Taint: &SessionTaintState{Tainted: true, Sources: ["achat"], Endorsed: false}`
- WHEN агент вызывает `read_file` для `internal/harness/policy.go`
- THEN `EvaluateIFCCapabilityGate` не блокирует вызов и `PolicyEngine.Evaluate` возвращает `DecisionAllow`

### Requirement: Снятие блокировки после явного подтверждения человека (endorsement)

Когда `Taint != nil`, `Taint.Tainted == true` и `Taint.Endorsed == true`, система MUST не блокировать side-effect инструменты по правилу IFC.

#### Scenario: Запись разрешена после endorsement
- GIVEN `PolicyEngine` в фазе `implement` с `Taint: &SessionTaintState{Tainted: true, Sources: ["owa"], Endorsed: true}`
- WHEN агент вызывает `write_file` для `internal/harness/example.go`
- THEN `EvaluateIFCCapabilityGate` не блокирует вызов и `PolicyEngine.Evaluate` возвращает `DecisionAllow`

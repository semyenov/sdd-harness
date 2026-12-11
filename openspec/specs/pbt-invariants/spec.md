# Спецификация PBT-инвариантов, выводимых из спецификаций

## ADDED Requirements

### Requirement: Разбор опциональных блоков Invariant из Markdown OpenSpec

`ParseSpecInvariants` SHALL разбирать опциональные блоки `#### Invariant: <title>` из Markdown-файлов OpenSpec, извлекая условия `FORALL` и `HOLDS`, а также описания свойств в свободной форме, при этом игнорируя заголовки внутри огражденных блоков кода.

#### Scenario: Разбор блока инварианта с FORALL и HOLDS
- **GIVEN** документ OpenSpec Markdown, содержащий блок `#### Invariant: Round-trip serialization` со строками `- FORALL valid payloads` и `- HOLDS decode(encode(p)) == p`
- **WHEN** вызывается `ParseSpecInvariants` для этого Markdown
- **THEN** возвращается один `SpecInvariant` со значениями `Title` равным `Round-trip serialization`, `ForAll` равным `valid payloads` и `Holds` равным `decode(encode(p)) == p`

#### Scenario: Разбор описания инварианта в свободной форме и игнорирование огражденных блоков кода
- **GIVEN** документ OpenSpec Markdown, содержащий блок `#### Invariant: Monotonic sequence` с текстовым описанием и огражденный блок кода, содержащий `#### Invariant: Fake example`
- **WHEN** вызывается `ParseSpecInvariants` для этого Markdown
- **THEN** возвращается только `Monotonic sequence` с заполненным полем `Description`
- **AND** заголовок внутри огражденного блока кода игнорируется

### Requirement: Проверка тестового покрытия инвариантов через Go AST

`CheckInvariantTestCoverage` SHALL сканировать файлы `*_test.go` в каталоге `testDir` с помощью `go/ast` на наличие функций верхнего уровня `Fuzz*` и `TestProperty*` и сообщать, какие объявленные элементы `SpecInvariant` покрыты, а какие не покрыты.

#### Scenario: Подходящие функции Fuzz и TestProperty помечают инварианты как покрытые
- **GIVEN** два объявленных инварианта `Round-trip serialization` и `Monotonic sequence` и каталог тестов, содержащий `FuzzRoundTripSerialization` и `TestPropertyMonotonicSequence`
- **WHEN** вызывается `CheckInvariantTestCoverage`
- **THEN** отчет содержит `Total` равным 2, `Covered` равным 2 и `Uncovered` равным 0
- **AND** для каждого элемента зафиксированы имя совпавшей функции и путь к файлу

#### Scenario: Отсутствующие fuzz- или property-тесты помечают инварианты как непокрытые
- **GIVEN** объявленный инвариант `Idempotent normalization` и каталог тестов, содержащий только `TestUnitNormalization`
- **WHEN** вызывается `CheckInvariantTestCoverage`
- **THEN** отчет содержит `Total` равным 1, `Covered` равным 0 и `Uncovered` равным 1
- **AND** элемент для `Idempotent normalization` имеет `Covered` равным false

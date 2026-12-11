# Спецификация бюджетов эрозии кода

## ADDED Requirements

### Requirement: Бюджет числа строк функции по Go AST

`CheckErosionBudgets` SHALL проверять все нетестовые `.go`-файлы в каталогах `cmd/` и `internal/` с помощью `go/parser` и `go/ast` и сообщать о любой функции, число строк которой превышает `MaxFunctionLOC` (по умолчанию `120`), в `OversizedFunctions` с соответствующим предупреждением.

#### Scenario: Функции в пределах бюджета LOC проходят проверку без предупреждений
- **GIVEN** Go-репозиторий с каталогами `cmd/` и `internal/`, где все нетестовые функции содержат не более 120 строк
- **AND** отсутствуют дублирующиеся блоки кода, превышающие `MaxCloneRatio`
- **WHEN** запускается `CheckErosionBudgets` с конфигурацией по умолчанию
- **THEN** `Passed` равно `true`
- **AND** `OversizedFunctions` пуст
- **AND** `Warnings` пуст

#### Scenario: Слишком большая функция нарушает бюджет LOC и выдает предупреждение
- **GIVEN** Go-репозиторий с нетестовой функцией в `internal/`, превышающей `MaxFunctionLOC`
- **WHEN** `CheckErosionBudgets` запускается на репозитории
- **THEN** `Passed` равно `false`
- **AND** `OversizedFunctions` содержит запись с путем к файлу, именем функции, диапазоном строк и точным числом строк
- **AND** `Warnings` содержит сообщение со ссылкой на слишком большую функцию

#### Scenario: Тестовые файлы исключаются из бюджетов эрозии
- **GIVEN** Go-репозиторий, в котором только файлы `*_test.go` содержат функции, превышающие `MaxFunctionLOC`, или дублирующиеся блоки
- **WHEN** `CheckErosionBudgets` запускается на репозитории
- **THEN** `Passed` равно `true`
- **AND** `OversizedFunctions` и `DuplicateBlocks` пусты

### Requirement: Детерминированный бюджет доли дублирования со скользящим окном

`CheckErosionBudgets` SHALL вычислять детерминированный показатель `CloneRatio` по нетестовым `.go`-файлам в `cmd/` и `internal/` с использованием хэша скользящего окна нормализованных строк кода с размером окна `MinDuplicateBlockLines` (по умолчанию `8`) и считать бюджет нарушенным, когда `CloneRatio` превышает `MaxCloneRatio` (по умолчанию `0.15`).

#### Scenario: Дублирующиеся блоки кода сверх порога доли дублирования нарушают бюджет
- **GIVEN** Go-репозиторий с повторяющимися нормализованными блоками кода длиной не менее `MinDuplicateBlockLines` строк в файлах `internal/`, так что `CloneRatio` превышает `MaxCloneRatio`
- **WHEN** `CheckErosionBudgets` запускается на репозитории
- **THEN** `Passed` равно `false`
- **AND** `CloneRatio` больше `MaxCloneRatio`
- **AND** `DuplicateBlocks` перечисляет хэши дублирующихся блоков и их расположение по файлам и строкам
- **AND** `Warnings` содержит предупреждение о превышении бюджета доли дублирования

#### Scenario: Повторные запуски дают детерминированные результаты
- **GIVEN** Go-репозиторий как со слишком большими функциями, так и с дублирующимися блоками
- **WHEN** `CheckErosionBudgets` запускается дважды с одной и той же конфигурацией
- **THEN** оба результата `ErosionReport` идентичны по полям `CloneRatio`, `OversizedFunctions`, `DuplicateBlocks` и `Warnings`

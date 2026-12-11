# Спецификация защиты тестов

## ADDED Requirements

### Requirement: Обнаружение вновь пропущенных Go-тестов

`CheckTestWeakening` SHALL сравнивать Go AST файла `*_test.go` до и после правок и формировать замечание `test_skipped`, когда существующая функция `Test*` получает новые вызовы `Skip`, `Skipf` или `SkipNow`.

#### Scenario: Добавление t.Skip в существующий тест вызывает test_skipped
- **GIVEN** файл `*_test.go` с существующей функцией `TestParse`, не содержащей вызовов `Skip`
- **WHEN** в `TestParse` добавляется `t.Skip("flaky")` и вызывается `CheckTestWeakening`
- **THEN** возвращенные замечания включают `test_skipped` для `TestParse`

#### Scenario: Сохранение существующего t.Skip не вызывает test_skipped
- **GIVEN** файл `*_test.go` с существующей функцией `TestIntegration`, уже содержащей `t.Skip("requires docker")`
- **WHEN** выполняется рефакторинг несвязанных строк в `TestIntegration` без добавления новых вызовов `Skip`
- **THEN** `CheckTestWeakening` не формирует `test_skipped` для `TestIntegration`

### Requirement: Обнаружение удаленных Go-тестов

`CheckTestWeakening` SHALL формировать замечание `test_deleted` для каждой функции верхнего уровня `Test*`, присутствующей в `beforeSrc` и отсутствующей в `afterSrc`.

#### Scenario: Удаление существующей функции Test вызывает test_deleted
- **GIVEN** файл `*_test.go`, содержащий `TestAlpha` и `TestBeta`
- **WHEN** `TestBeta` удаляется из `afterSrc` и вызывается `CheckTestWeakening`
- **THEN** возвращенные замечания включают `test_deleted` для `TestBeta`
- **AND** для `TestAlpha` замечание не формируется

### Requirement: Обнаружение резкого сокращения проверок в существующих Go-тестах

`CheckTestWeakening` SHALL подсчитывать вызовы проверок (`Fatal`, `Fatalf`, `Error`, `Errorf`, `Fail`, `FailNow`, `assert.*`, `require.*`) в каждой существующей функции `Test*` и формировать замечание `assertions_reduced`, когда число проверок падает до нуля или уменьшается как минимум на 50 процентов.

#### Scenario: Резкое сокращение проверок вызывает assertions_reduced
- **GIVEN** файл `*_test.go` с функцией `TestValidate`, содержащей 4 вызова проверок
- **WHEN** `TestValidate` редактируется так, что остается только 1 вызов проверки, и вызывается `CheckTestWeakening`
- **THEN** возвращенные замечания включают `assertions_reduced` для `TestValidate` со значениями `BeforeAssertions` равным 4 и `AfterAssertions` равным 1

#### Scenario: Рефакторинг без ослабления тестов не формирует замечаний
- **GIVEN** файл `*_test.go` с функцией `TestValidate`, содержащей 3 вызова проверок
- **WHEN** `TestValidate` подвергается рефакторингу с сохранением всех 3 проверок и добавлением нового теста `TestExtra`
- **THEN** `CheckTestWeakening` не возвращает замечаний

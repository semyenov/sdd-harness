# Capability: go-maintainability-and-tests

## Requirements

### Requirement: Independent context search sources

Гибридный поиск SHALL дождаться запущенных источников и сохранить пригодный результат каждого доступного источника независимо от ошибки другого.

#### Scenario: Semantic source fails during hybrid search

- **GIVEN** PostgreSQL возвращает совпадение, а OpenViking возвращает ошибку
- **WHEN** запускается гибридный поиск
- **THEN** совпадение PostgreSQL входит в результат

### Requirement: Deterministic OpenViking cooldown verification

Автоматизированный тест SHALL проверять переходы circuit breaker с виртуальным временем.

#### Scenario: One probe can recover an open breaker

- **GIVEN** breaker открыт после достижения порога ошибок
- **WHEN** виртуальное время достигает конца cooldown и пробный вызов успешен
- **THEN** breaker снова пропускает обычные вызовы

### Requirement: Disposable PostgreSQL integration test

Пилотный тест миграций SHALL поддерживать запуск в одноразовом контейнере PostgreSQL 17 и по явно переданному тестовому DSN.

#### Scenario: Explicit container run without a DSN

- **GIVEN** Docker доступен и тестовый DSN отсутствует
- **WHEN** запускается выделенная цель Make
- **THEN** тест выполняет миграции в PostgreSQL 17 и очищает контейнер

#### Scenario: Explicit DSN run

- **GIVEN** установлен `SDD_TEST_POSTGRES_DSN` одноразовой базы
- **WHEN** запускается пилотный тест
- **THEN** тест выполняет миграции по этому DSN без запуска контейнера

### Requirement: Structured context assembly assertions

Выбранный тест сборки контекста SHALL сравнивать упорядоченный структурированный результат и показывать различия в диагностике.

#### Scenario: Context assembly returns ordered results

- **GIVEN** тестовая сборка получает материалы из нескольких источников
- **WHEN** результат сравнивается с ожидаемым
- **THEN** сравнение проверяет значимые поля и порядок материалов, а различие отображается в диагностике

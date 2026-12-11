# Capability: ctx-cli-and-home

## ADDED Requirements

### Requirement: Выбор языка спецификаций при инициализации репозитория (ctx init --lang)
Команда `ctx init` SHALL поддерживать необязательный флаг `--lang` (алиас `--language`) со значениями `ru` или `en`. При указании флага команда MUST валидировать значение до внесения изменений на диск и записывать `language: <lang>` в `openspec/config.yaml` как при создании нового файла, так и при обновлении существующего `openspec/config.yaml` без перезаписи остальных секций.

#### Scenario: Инициализация нового репозитория с флагом --lang ru
- **GIVEN** новый Git-репозиторий без каталога `openspec/`
- **WHEN** разработчик запускает `ctx init --dir <repo> --lang ru`
- **THEN** создается `openspec/config.yaml` с полем `language: ru`, а `InitRepoResult.Language` содержит `"ru"`

#### Scenario: Обновление языка в существующем репозитории без --force
- **GIVEN** Git-репозиторий с существующим `openspec/config.yaml`, содержащим `canonical_capabilities` и `rules`
- **WHEN** разработчик запускает `ctx init --dir <repo> --lang ru`
- **THEN** в `openspec/config.yaml` добавляется или обновляется `language: ru` без потери существующих секций, а шаг `openspec_config` получает статус `updated`

#### Scenario: Неподдерживаемое значение --lang отклоняется до записи файлов
- **GIVEN** Git-репозиторий
- **WHEN** разработчик запускает `ctx init --dir <repo> --lang fr`
- **THEN** команда завершается с ненулевым кодом возврата и понятным сообщением об ошибке, не создавая и не изменяя файлы

### Requirement: Просмотр и переключение языка спецификаций (ctx spec lang / ctx agent spec lang)
Команды `ctx spec lang` и `ctx agent spec lang` SHALL позволять просмотреть текущий настроенный и эффективный язык из `openspec/config.yaml` (без позиционного аргумента) либо переключить его на `ru` или `en` (с позиционным аргументом).

#### Scenario: Просмотр текущего языка спецификаций
- **GIVEN** репозиторий с `openspec/config.yaml`, где задано `language: ru`
- **WHEN** выполняется `ctx agent spec lang --dir <repo>`
- **THEN** команда выводит текущий язык `ru` и завершается с кодом 0

#### Scenario: Переключение языка спецификаций командой spec lang
- **GIVEN** репозиторий с `openspec/config.yaml`
- **WHEN** выполняется `ctx spec lang en --dir <repo>`
- **THEN** поле `language` в `openspec/config.yaml` обновляется на `en`, а все остальные секции конфигурации сохраняются

### Requirement: Переопределение языка каркаса в ctx agent start и локализация черновика AGENTS.md
Команда `ctx agent start` SHALL поддерживать необязательный флаг `--lang` (алиас `--language`) для явного выбора языка создаваемого каркаса OpenSpec поверх значения в `openspec/config.yaml`. Генератор черновиков `openspec.GenerateDiscoverDrafts` SHOULD формировать стартовый `AGENTS.md` на языке `cfg.EffectiveLanguage()`.

#### Scenario: Запуск ctx agent start с явным --lang ru
- **GIVEN** репозиторий без поля `language` в `openspec/config.yaml`
- **WHEN** агент запускает `ctx agent start demo-feature --why "Тест" --lang ru`
- **THEN** каркас изменения в `openspec/changes/demo-feature/` создается на русском языке и проходит `ctx agent spec validate`

#### Scenario: Генерация черновика AGENTS.md учитывает language=ru
- **GIVEN** репозиторий с `openspec/config.yaml`, содержащим `language: ru`
- **WHEN** вызывается `openspec.GenerateDiscoverDrafts`
- **THEN** созданный `AGENTS.md` содержит русскоязычные заголовки и инструкции верификации

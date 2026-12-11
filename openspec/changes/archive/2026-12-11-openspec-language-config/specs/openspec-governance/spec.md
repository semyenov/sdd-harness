# Capability: openspec-governance

## ADDED Requirements

### Requirement: Настраиваемый язык спецификаций в openspec/config.yaml
Конфигурация `openspec/config.yaml` SHALL поддерживать необязательное поле `language` со значениями `ru` или `en` (без учета регистра и пробелов). При отсутствии поля `language` система MUST сохранять обратную совместимость с эффективным языком `en`, а при указании неподдерживаемого значения валидатор MUST возвращать ошибку валидации с указанием `openspec/config.yaml`.

#### Scenario: Загрузка и нормализация поддерживаемого языка
- **GIVEN** в репозитории присутствует `openspec/config.yaml` с полем `language: RU`
- **WHEN** вызывается `openspec.LoadConfig`
- **THEN** поле `Config.Language` нормализуется к `"ru"`, а `EffectiveLanguage()` возвращает `"ru"`

#### Scenario: Отсутствующее поле language сохраняет обратную совместимость
- **GIVEN** в репозитории присутствует `openspec/config.yaml` без поля `language`
- **WHEN** вызываются `openspec.LoadConfig` и `openspec.ValidateAllActive`
- **THEN** валидация конфигурации проходит без ошибок, а `EffectiveLanguage()` возвращает `"en"`

#### Scenario: Неподдерживаемый язык отклоняется валидатором
- **GIVEN** в `openspec/config.yaml` указано `language: de`
- **WHEN** выполняется `openspec.ValidateAllActive` или `openspec.ValidateChange`
- **THEN** возвращается ошибка валидации для `openspec/config.yaml` с перечислением поддерживаемых значений `ru` и `en`

### Requirement: Валидация соответствия языка текста спецификаций
Если в `openspec/config.yaml` явно задан `language` (`ru` или `en`), валидатор OpenSpec SHALL проверять соответствие языка прозы спецификаций настроенному значению в активных дельта-спецификациях (`ValidateChange`) и в базовых спецификациях `openspec/specs/*/spec.md` (`ValidateAllActive`). При анализе языка валидатор MUST игнорировать блоки кода, инлайн-идентификаторы в обратных кавычках, URL, аббревиатуры в верхнем регистре и обязательные структурные маркеры OpenSpec (`ADDED`, `MODIFIED`, `REMOVED`, `Requirements`, `Requirement`, `Scenario`, глаголы RFC 2119 и `GIVEN`/`WHEN`/`THEN`/`AND`).

#### Scenario: Русскоязычная спецификация с техническими терминами проходит проверку при language=ru
- **GIVEN** в `openspec/config.yaml` задано `language: ru`
- **WHEN** валидируется спецификация на русском языке с глаголами `SHALL`/`MUST`, условиями `GIVEN`/`WHEN`/`THEN` и идентификаторами в обратных кавычках
- **THEN** `ValidateSpecLanguage` не возвращает ошибок

#### Scenario: Англоязычная спецификация отклоняется при language=ru
- **GIVEN** в `openspec/config.yaml` задано `language: ru`
- **WHEN** валидируется спецификация, текст требований и сценариев которой написан на английском языке
- **THEN** `ValidateChange` и `ValidateAllActive` возвращают ошибку несоответствия языка для этого файла спецификации

#### Scenario: Русскоязычная спецификация отклоняется при language=en
- **GIVEN** в `openspec/config.yaml` задано `language: en`
- **WHEN** валидируется спецификация, текст требований и сценариев которой написан на русском языке
- **THEN** `ValidateChange` и `ValidateAllActive` возвращают ошибку несоответствия языка для этого файла спецификации

### Requirement: Безопасное обновление языка в openspec/config.yaml
Функция `openspec.SetConfigLanguage` SHALL валидировать переданный код языка (`ru` или `en`) и обновлять или добавлять поле `language:` в `openspec/config.yaml`, сохраняя существующие секции `schema`, `base_branch`, `canonical_capabilities`, `context`, `rules` и комментарии.

#### Scenario: Переключение языка в существующем openspec/config.yaml сохраняет все остальные секции
- **GIVEN** в `openspec/config.yaml` определены `schema`, `canonical_capabilities`, `context` и `rules` без поля `language`
- **WHEN** вызывается `openspec.SetConfigLanguage(repoRoot, "ru")`
- **THEN** в файл записывается `language: ru`, а все существующие секции и комментарии остаются нетронутыми

### Requirement: Локализованный каркас изменений OpenSpec и распознавание плейсхолдеров
Генератор каркаса изменений (`ScaffoldOpenSpecChange` / `ScaffoldOpenSpecChangeWithLang`) SHALL формировать `proposal.md`, `design.md`, `tasks.md` и `specs/<cap>/spec.md` на языке `ru` или `en` в соответствии с явным параметром или полем `language` в `openspec/config.yaml`, сохраняя обязательные структурные маркеры OpenSpec. Функция `openspec.IsScaffoldSpecPlaceholder` MUST распознавать нетронутые шаблоны-заглушки на обоих языках (`ru` и `en`).

#### Scenario: Создание каркаса изменения при language=ru
- **GIVEN** в `openspec/config.yaml` установлено `language: ru`
- **WHEN** вызывается `ScaffoldOpenSpecChange` для нового изменения
- **THEN** созданные `proposal.md`, `design.md`, `tasks.md` и `specs/<cap>/spec.md` содержат русскоязычный шаблон, проходят `ValidateChange` без ошибок и распознаются функцией `IsScaffoldSpecPlaceholder`

#### Scenario: Создание каркаса изменения при language=en
- **GIVEN** в `openspec/config.yaml` установлено `language: en` или поле `language` отсутствует
- **WHEN** вызывается `ScaffoldOpenSpecChange` для нового изменения
- **THEN** созданные файлы содержат англоязычный шаблон, проходят `ValidateChange` без ошибок и распознаются функцией `IsScaffoldSpecPlaceholder`

### Requirement: Единый русский язык базовых спецификаций репозитория sdd-harness
В репозитории `sdd-harness` файл `openspec/config.yaml` SHALL задавать `language: ru`, а все базовые спецификации в `openspec/specs/*/spec.md` MUST быть переведены на русский язык без потери требований и сценариев и проходить `ctx agent spec validate --dir .`.

#### Scenario: Полная валидация переведенных базовых спецификаций
- **GIVEN** в `openspec/config.yaml` установлено `language: ru` и все файлы `openspec/specs/*/spec.md` переведены на русский язык
- **WHEN** выполняется `ctx agent spec validate --dir .`
- **THEN** команда завершается с кодом 0 и выводит `openspec validation OK`

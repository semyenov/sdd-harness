# Capability: security-and-audit

## MODIFIED Requirements

### Requirement: Fail-closed сканирование секретов в internal/security и изоляция серверных зависимостей

Единый пакет `internal/security` (`Scanner`, `NewScanner`, `DetectSecrets`, `SanitizeForIngestion`) MUST объединять стандартный набор правил `github.com/zricethezav/gitleaks/v8/detect` с явными детекторами приватных PEM-ключей (`pem-private-key`), Bearer-токенов (`bearer-token`), явных присваиваний секретов/паролей (`generic-secret-assignment`) и встроенных в URL учетных данных (`url-embedded-credentials`), возвращая метаданные `SecretFinding` (`RuleID`, `Description`, `Line`) без раскрытия самого секретного значения.

Обнаружение секретов MUST работать строго в режиме fail-closed:
- При `s == nil || s.detector == nil` метод `DetectSecrets` MUST немедленно (до проверки пустоты входного текста) возвращать синтетическую блокирующую находку `SecretFinding{RuleID: "scanner-uninitialized", Description: "secret scanner detector is not initialized"}` вместо молчаливого пропуска `gitleaks`. Следовательно, вызов `SanitizeForIngestion` на `nil` или нулевом значении `&Scanner{}` MUST завершаться блокировкой fail-closed (пустая очищенная строка `""` и непустой список находок с `RuleID == "scanner-uninitialized"`).
- Детектор `reExplicitSecret` (`generic-secret-assignment`) MUST покрывать значения длиной от 12 символов, включая Base64-выравнивание (`=`) и типовые символы пунктуации паролей (`!`, `@`, `#`, `$`, `%`, `^`, `&`, `*`, `~`).
- Детектор `url-embedded-credentials` MUST обнаруживать URL с встроенными учетными данными в userinfo секции authority (например, `postgres://<user>:<pass>@host`, `https://<user>:<token>@host`, `redis://:<secret>@host`), не вызывая ложных срабатываний на обычные URL без учетных данных и на адреса электронной почты.
- Все fallback-детекторы на регулярных выражениях (`pem-private-key`, `bearer-token`, `generic-secret-assignment`, `url-embedded-credentials`) MUST вычислять точный 1-based номер строки `Line` (>= 1) для каждого совпадения вместо зашитого `Line: 0`, дедуплицируя находки по паре `(RuleID, Line)`.
- Любое срабатывание блокирует загрузку материалов, спецификаций, предложений, навыков и личных источников в OpenViking/CTX Hub, а также блокирует отправку промптов модели на хуке `BeforeTurn`. Серверные пакеты (`cmd/ctx-serve`, `internal/api`, `internal/jobs`, `internal/mcp`, `internal/sources/*`) MUST использовать `internal/security` и MUST NOT импортировать `internal/harness`.

#### Scenario: Найденный секрет блокирует загрузку в OpenViking и промпт на BeforeTurn без раскрытия значения
- **GIVEN** текст документа или пользовательского промпта, содержащий приватный PEM-ключ или заголовок `Authorization: Bearer <token>`
- **WHEN** вызывается `Scanner.SanitizeForIngestion` перед публикацией в OpenViking/CTX Hub или `Engine.Handle` на событии `BeforeTurn`
- **THEN** загрузка и вызов модели блокируются в режиме fail-closed с указанием `RuleID`, а исходное значение секрета не возвращается и не логируется

#### Scenario: Серверные пакеты изолированы от internal/harness
- **GIVEN** дерево пакетов `internal/api`, `internal/jobs`, `internal/mcp` и `internal/sources/...`
- **WHEN** выполняется проверка зависимостей (`ctx agent arch check` или `go list`)
- **THEN** ни один серверный пакет не импортирует `internal/harness`, используя `internal/security` для сканирования секретов и маскирования PII

#### Scenario: Nil или неинициализированный Scanner блокирует обработку fail-closed
- **GIVEN** указатель `(*Scanner)(nil)` или нулевое значение `&Scanner{}` (с `detector == nil`) и чистый или пустой входной текст
- **WHEN** вызываются `DetectSecrets` или `SanitizeForIngestion`
- **THEN** `DetectSecrets` возвращает `SecretFinding{RuleID: "scanner-uninitialized", Description: "secret scanner detector is not initialized"}`
- **AND** `SanitizeForIngestion` возвращает пустую строку `""` и непустой список находок, блокируя операцию fail-closed

#### Scenario: Явные секреты с Base64/пунктуацией и учетные данные в URL блокируются с 1-based номером строки
- **GIVEN** инициализированный `Scanner` и многострочный текст, где на строке 2 указано присваивание пароля с пунктуацией (`password=<12+-char-with-punctuation>`), на строке 4 указано присваивание Base64-ключа с выравниванием `=` (`api_key=<base64-value>=`), а на строке 6 указан URL с встроенными учетными данными (`postgres://<user>:<pass>@db.internal:5432/ctx` или `https://<user>:<token>@git.example.com/repo.git`)
- **WHEN** вызывается `Scanner.DetectSecrets` и `Scanner.SanitizeForIngestion`
- **THEN** возвращаются находки `generic-secret-assignment` с `Line: 2` и `Line: 4` и `url-embedded-credentials` с `Line: 6` без раскрытия значений секретов
- **AND** `SanitizeForIngestion` возвращает пустую очищенную строку `""`

#### Scenario: Безопасные URL без учетных данных не вызывают ложных срабатываний
- **GIVEN** инициализированный `Scanner` и текст, содержащий `https://docs.example.com/guide`, `postgres://db.internal:5432/ctx` и обычный адрес электронной почты `<user>@<domain>`
- **WHEN** вызывается `Scanner.DetectSecrets`
- **THEN** список находок секретов пуст (`len(findings) == 0`)

### Requirement: Детерминированное маскирование российских персональных данных (PII)

Функция `security.RedactPII` (и `security.RedactPIIWithStats`) SHALL детерминированно заменять российские персональные идентификаторы и контактные данные на стабильные заглушки до сохранения в общий контекст, публикации в OpenViking или выгрузки в CSV: 20-значные банковские счета (`[REDACTED:ACCOUNT]`), 16-значные номера карт (`[REDACTED:CARD]`), СНИЛС (`[REDACTED:SNILS]`), паспортные реквизиты (`[REDACTED:PASSPORT]`), ОГРН (`[REDACTED:OGRN]`), ИНН (`[REDACTED:INN]`), адреса электронной почты (`[REDACTED:EMAIL]`) и российские номера телефонов (`[REDACTED:PHONE]`).

Регулярные выражения PII MUST соблюдать строгие границы слов и чисел:
- Шаблон `rePhoneRU` MUST ограничивать левую и правую границы так, чтобы числовые идентификаторы и временные метки длиной от 12 цифр, содержащие цифру `8` с последующими 10 цифрами (например, `<prefix>8<10-digits>`), не маскировались ложно, при сохранении маскирования валидных российских телефонов с `+7` и `8`.
- Шаблоны `reINN` и `reOGRN` MUST использовать границы слов, корректные для кириллицы и латиницы в Go RE2, а также правую цифровую границу, чтобы английские или русские слова с подстрокой `inn`/`ogrn` (например, слово `"beginning"` перед 10-значным числом) и префиксы более длинных чисел (13+ цифр после ИНН, 16+ цифр после ОГРН) не маскировались ложно.
- Шаблон `reSNILS` MUST поддерживать как пробельный (`NNN-NNN-NNN CC`), так и дефисный (`NNN-NNN-NNN-CC`) разделитель перед 2-значным контрольным числом и MUST требовать цифровых/словесных границ с обеих сторон, исключая ложные срабатывания на более длинные числовые последовательности.
- Метод `SanitizeForIngestion` MUST сначала выполнять fail-closed проверку на секреты и возвращать очищенный от PII текст только при нулевом числе найденных секретов.

#### Scenario: Текст с российскими PII заменяется на стабильные заглушки
- **GIVEN** строка с email, российским телефоном формата `+7 (XXX) XXX-XX-XX`, СНИЛС, ИНН, номером карты и 20-значным счетом без секретов
- **WHEN** вызывается `Scanner.SanitizeForIngestion`
- **THEN** возвращается пустой список `SecretFinding`, а все персональные данные заменены на `[REDACTED:EMAIL]`, `[REDACTED:PHONE]`, `[REDACTED:SNILS]`, `[REDACTED:INN]`, `[REDACTED:CARD]` и `[REDACTED:ACCOUNT]`

#### Scenario: СНИЛС маскируется как с пробелом, так и с дефисом перед контрольным числом
- **GIVEN** текст, содержащий СНИЛС в обоих форматах: с пробелом (`NNN-NNN-NNN CC`) и с дефисом (`NNN-NNN-NNN-CC`) перед 2-значной контрольной суммой
- **WHEN** вызывается `security.RedactPIIWithStats`
- **THEN** оба значения заменены на `[REDACTED:SNILS]` и `stats["SNILS"] == 2`

#### Scenario: Длинные числовые ID, английские слова с подстрокой inn и числа неверной длины не маскируются ложно
- **GIVEN** технический текст, содержащий 12+ значные числовые идентификаторы/временные метки с `8` и 10 последующими цифрами, фразу со словом `"beginning"` перед 10-значным числом, `ИНН` с 13-значным числом, `ОГРН` с 16-значным числом и СНИЛС-подобные последовательности с лишней ведущей или хвостовой цифрой (`NNNN-NNN-NNN-CC`, `NNN-NNN-NNN-CCC`)
- **WHEN** вызывается `security.RedactPIIWithStats`
- **THEN** исходная строка возвращается без изменений и карта статистики `stats` пуста

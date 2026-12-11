# Спецификация усиления безопасности Go 1.25+

## Requirements

### Requirement: Изоляция каталогов на уровне ОС для маркеров и событий очереди аудита

`AuditSpool` SHALL использовать `os.OpenRoot` (с закрытием дескриптора корня через `defer root.Close()`) для чтения, записи и удаления файлов внутри `markersDir` и `eventsDir`, чтобы обход пути (path traversal) и выход за пределы каталога через символические ссылки отклонялись на границе ОС.

#### Scenario: Обход пути в WritePendingMarker отклоняется
- **GIVEN** инициализированный `AuditSpool`
- **WHEN** вызывается `WritePendingMarker` с `ActionID`, содержащим сегменты обхода пути (например, `../escape`)
- **THEN** `WritePendingMarker` возвращает ненулевую ошибку
- **AND** за пределами `markersDir` не создается никакой файл

#### Scenario: Выход через символическую ссылку внутри markersDir отклоняется при чтении
- **GIVEN** инициализированный `AuditSpool` и символическая ссылка внутри `markersDir`, указывающая на файл за пределами `markersDir`
- **WHEN** `UnresolvedMarkers` или `ScanUnresolvedMarkers` читает `markersDir`
- **THEN** файл по символической ссылке за пределами `markersDir` отклоняется механизмом `os.Root`
- **AND** `ScanUnresolvedMarkers` срабатывает в отказобезопасном режиме (fail-closed), блокируя сессии

#### Scenario: Выход через символическую ссылку внутри eventsDir отклоняется при сбросе очереди
- **GIVEN** инициализированный `AuditSpool` и символическая ссылка внутри `eventsDir`, указывающая на файл за пределами `eventsDir`
- **WHEN** `FlushOnce` читает `eventsDir`
- **THEN** `FlushOnce` возвращает ненулевую ошибку без чтения целевого файла за пределами `eventsDir`

### Requirement: Эшелонированная защита от межсайтовых запросов для HTTP API и веб-интерфейса

`NewRouter` SHALL подключать middleware `http.NewCrossOriginProtection()` из Go 1.25 на маршрутизаторе, сохраняя при этом существующую проверку `X-CSRF-Token` для сессий с аутентификацией по cookie.

#### Scenario: Межсайтовый POST-запрос отклоняется со статусом 403 Forbidden
- **GIVEN** маршрутизатор, созданный функцией `NewRouter`
- **WHEN** поступает `POST`-запрос с заголовком `Sec-Fetch-Site: cross-site`
- **THEN** сервер отвечает HTTP-статусом `403 Forbidden`

#### Scenario: POST-запрос с того же источника проходит защиту от межсайтовых запросов
- **GIVEN** маршрутизатор, созданный функцией `NewRouter`
- **WHEN** поступает `POST`-запрос с заголовком `Sec-Fetch-Site: same-origin`
- **THEN** `http.CrossOriginProtection` пропускает запрос к нижележащим обработчикам

#### Scenario: Небраузерный POST-запрос без Sec-Fetch-Site или Origin проходит защиту от межсайтовых запросов
- **GIVEN** маршрутизатор, созданный функцией `NewRouter`
- **WHEN** поступает `POST`-запрос без заголовков `Sec-Fetch-Site` и `Origin`
- **THEN** `http.CrossOriginProtection` пропускает запрос к нижележащим обработчикам

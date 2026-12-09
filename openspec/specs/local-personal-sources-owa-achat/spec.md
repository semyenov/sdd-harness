# Specification: local-personal-sources-owa-achat

## Requirements

### Requirement: Локальный защищенный архив личных источников с маскированием
Пакет `internal/sources/localstore` MUST сохранять элементы личных источников (`owa`, `achat`) локально в помесячных JSONL-файлах с правами `0700` на каталоги и `0600` на файлы, выполнять дедупликацию по `ID` (с фиксацией `edited: true` при изменении тела) и очищать секреты и PII через `internal/security` до записи на диск.

#### Scenario: Сохранение, маскирование и поиск в локальном архиве
- WHEN элемент источника с текстом и потенциальным секретом сохраняется через `localstore.Upsert`
- THEN файл архива создается с правами `0600` и не содержит исходный сырой секрет
- AND повторный `Upsert` того же `ID` с измененным телом фиксирует обновленную версию с `Edited == true`
- AND `localstore.Search` находит актуальную версию элемента по подстроке

### Requirement: Read-only клиент Exchange OWA через NTLM без утечки учетных данных
Пакет `internal/sources/owa` MUST обращаться к Exchange OWA (`/owa/service.svc`) в режиме только чтения, вызывая нативный `curl --ntlm --noproxy * -K -` через `os/exec` с явным срезом аргументов и передавая учетные данные исключительно через `stdin` (никогда в аргументах командной строки или логах).

#### Scenario: Чтение списка писем OWA с ретраем 401 и защитой кредов
- WHEN вызывается `owa.Client.Recent` и первый ответ OWA возвращает HTTP `401`
- THEN клиент повторяет запрос один раз и успешно парсит список писем `FindItem`
- AND логин и пароль отсутствуют в списке аргументов `argv`, а передаются только через `stdin`

### Requirement: Read-only CDP-клиент А-Чата на чистом Go с защитой непрочитанных
Пакет `internal/sources/achat` MUST подключаться к локальному Chromium DevTools Protocol А-Чата на чистом Go (без Node.js) для чтения списка чатов и расшифрованных сообщений и MUST пропускать чаты с `unread > 0`, если не указан флаг `MarkRead`.

#### Scenario: Синхронизация чатов А-Чата с пропуском непрочитанных
- WHEN вызывается `achat.Client.Since` с `MarkRead == false` и сервер CDP возвращает один прочитанный чат и один чат с `unread == 3`
- THEN сообщения из прочитанного чата возвращаются клиентом
- AND чат с `unread == 3` пропускается и попадает в список `Skipped` без открытия чата

### Requirement: CLI команды ctx source и fail-closed привязка к задаче
Бинарник `ctx` MUST предоставлять подкоманды `ctx source sync`, `ctx source search`, `ctx source show` и `ctx source attach`. Команда `ctx source attach` MUST проверять прикладываемый элемент fail-closed сканером секретов перед отправкой в `ctx-serve` и по умолчанию использовать аудиторию `restricted`.

#### Scenario: Поиск, просмотр и fail-closed attach через CLI
- WHEN пользователь выполняет `ctx source search` и `ctx source show` по локальному архиву
- THEN CLI выводит найденные записи в человекочитаемом виде или `--json`
- AND при попытке `ctx source attach` элемента, содержащего сырой секрет, команда завершается ошибкой и не отправляет запрос в `ctx-serve`

### Requirement: Приоритетный выбор вкладки achat24.ru в CDP /json/list
При выборе CDP-таргета в `internal/sources/achat` клиент MUST в первую очередь выбирать вкладку `type == "page"`, чей `url` содержит `URLFilter` (по умолчанию `achat24.ru`, переопределяется `ACHAT_URL_FILTER`), и MUST сохранять fallback на первую вкладку `type == "page"` для совместимости с десктопным приложением `А-Чат.app`.

#### Scenario: Выбор вкладки achat24.ru среди нескольких вкладок браузера
- WHEN CDP `/json/list` возвращает несколько вкладок `type == "page"`, где первой идет посторонняя страница, а второй — `https://achat24.ru/#/`
- THEN клиент выбирает `webSocketDebuggerUrl` вкладки `https://achat24.ru/#/`

### Requirement: Корректный формат FieldURI и заголовка X-Requested-With для OWA JSON API
Клиент `internal/sources/owa` MUST передавать `FieldURI` в формате коротких имен Exchange OWA JSON (`Subject`, `DateTimeReceived`, `From`, `Body`, `Attachments` без префиксов `item:`/`message:`) и заголовок `X-Requested-With: XMLHttpRequest`.

#### Scenario: Запрос FindItem передает корректный FieldURI и X-Requested-With
- WHEN вызывается `owa.Client.Recent`
- THEN JSON-тело запроса содержит `"FieldURI":"Subject"` и не содержит `"item:Subject"`
- AND запрос включает заголовок `X-Requested-With: XMLHttpRequest`

### Requirement: Ключ __type первым в каждом JSON-объекте OWA-запроса
Клиент `internal/sources/owa` MUST сериализовать запросы Exchange OWA через типизированные структуры с полем `Type string \`json:"__type"\`` на первой позиции каждого объекта, чтобы удовлетворять требованиям WCF `DataContractJsonSerializer`.

#### Scenario: Сериализация FindItem помещает __type первым ключом
- WHEN вызывается `owa.Client.Recent`
- THEN JSON-тело запроса начинается с `{"__type":"FindItemJsonRequest:#Exchange"` и вложенные объекты `Header`, `Body`, `ItemShape`, `PropertyUri` также начинаются с `{"__type":`

# Delta Spec: sources-and-personal-connectors

## MODIFIED Requirements

### Requirement: Индексатор Confluence Data Center с PAT/Basic и кастомным CA
Пакет `internal/sources/confluence` SHALL загружать настроенные страницы (`page_ids`) и пространства (`space_keys`) через REST API v1 Confluence Data Center (`/rest/api/content`), поддерживая аутентификацию `pat` (`Authorization: Bearer`, по умолчанию) и `basic`, корпоративные корневые сертификаты CA (`ca_pem_path`, TLS 1.2+), пагинацию пространств по `_links.next` и ограниченный retry/backoff при ответах HTTP `429` и `503`. Клиент MUST преобразовывать HTML (`body.view` с fallback на `body.storage`) в GFM Markdown (`html-to-markdown/v2`), извлекать оглавление TOC, выполнять fail-closed сканирование секретов и маскирование PII, сохранять версии в PostgreSQL и публиковать отложенные намерения в `viking://resources/confluence/<space>/<page_id>.md` через общий механизм `sources.PublishPendingIntents`. При исчерпании повторных попыток или неповторяемых ошибках HTTP `4xx`/`5xx` от Confluence индексатор MUST фиксировать санитизированную ошибку синхронизации и сохранять ранее индексированные снимки материалов без удаления.

#### Scenario: Синхронизация страницы Confluence DC с PAT и пользовательским CA
- **GIVEN** источник `confluence_dc` настроен с внутренним HTTPS URL, `auth_mode="pat"` и валидным `ca_pem_path`
- **WHEN** выполняется `confluence.Sync` для заданной страницы с HTML в `body.view`
- **THEN** страница загружается с заголовком `Authorization` в режиме Bearer, конвертируется в чистый Markdown, проходит маскирование PII и проверку секретов
- **AND** сохраняется в PostgreSQL и публикуется в `viking://resources/confluence/<space>/<page_id>.md`

#### Scenario: Сохранение предыдущих снимков при временной недоступности Confluence
- **GIVEN** страница Confluence уже была успешно синхронизирована ранее и присутствует в PostgreSQL
- **WHEN** очередной запуск `confluence.Sync` получает устойчивый HTTP `503` от Confluence DC на всех повторных попытках
- **THEN** ошибка с кодом `HTTP 503` фиксируется через `RecordSourceSyncResult`, а ранее сохраненная версия материала остается доступной для поиска и Context Pack

## ADDED Requirements

### Requirement: Пагинация пространств Confluence Data Center с ограничением объема и защитой ссылок
Метод `confluence.Client.FetchSpacePages` SHALL выполнять последовательную пагинацию по `_links.next` для `GET /rest/api/content`, используя ограниченный размер одной HTTP-страницы (`PageSize`, по умолчанию `50`, не более `200`). При `MaxPages <= 0` клиент MUST обойти все доступные страницы пространства до отсутствия `_links.next` или пустого списка `results`; при `MaxPages > 0` клиент MUST вернуть не более `MaxPages` страниц и прекратить дальнейшие запросы по достижении лимита. Разрешение `_links.next` MUST поддерживать `BaseURL` с context-path (не теряя и не дублируя префикс пути), сохранять параметр `expand=body.view,body.storage,version,space` и дедуплицировать повторяющиеся `Page.ID` в рамках прохода. Клиент MUST работать в режиме fail-closed при нарушении инвариантов пагинации: абсолютная ссылка `_links.next` на иной хост или схему относительно `BaseURL` MUST отклоняться ошибкой без отправки HTTP-запроса и заголовка `Authorization`, а повторно встреченный URL `_links.next` MUST прерывать обход ошибкой обнаружения цикла.

#### Scenario: Многостраничная выгрузка пространства через _links.next с context-path и дедупликацией
- **GIVEN** сервер Confluence DC размещен по `BaseURL` с context-path `/confluence` и отдает 3 страницы пространства `ENG` через `_links.next`, причем на стыке второй и третьей страниц один `Page.ID` повторяется из-за конкурентного обновления
- **WHEN** вызывается `FetchSpacePages(ctx, "ENG", 0)` с `PageSize=2`
- **THEN** клиент последовательно запрашивает все 3 страницы по корректно разрешенным URL внутри `/confluence/rest/api/content`
- **AND** возвращает полный набор уникальных страниц пространства без дублей и без усечения

#### Scenario: Ограничение выгрузки пространства явным лимитом MaxPages
- **GIVEN** пространство `DOCS` в Confluence DC содержит 10 страниц, разбитых на порции по 3 элемента с заполненным `_links.next`
- **WHEN** вызывается `FetchSpacePages(ctx, "DOCS", 5)` с `PageSize=3`
- **THEN** клиент выполняет только 2 HTTP-запроса (не запрашивая 3-ю и 4-ю страницы)
- **AND** возвращает ровно 5 страниц

#### Scenario: Fail-closed блокировка междоменной ссылки _links.next без утечки Authorization
- **GIVEN** первая страница ответа `FetchSpacePages` возвращает `_links.next`, указывающий на внешний хост, отличный от `BaseURL`
- **WHEN** выполняется `FetchSpacePages` с настроенным режимом аутентификации `pat` или `basic`
- **THEN** метод завершается ошибкой отклонения недоверенного хоста
- **AND** на внешний хост не выполняется ни одного HTTP-запроса и не передается заголовок `Authorization`

#### Scenario: Прерывание бесконечного цикла при повторяющемся _links.next
- **GIVEN** сервер Confluence DC возвращает непустой список `results` и `_links.next`, совпадающий с уже запрошенным URL
- **WHEN** выполняется `FetchSpacePages`
- **THEN** клиент немедленно прекращает пагинацию и возвращает ошибку обнаружения цикла без зацикливания

### Requirement: Ограниченные повторные попытки и backoff при HTTP 429 и 503 в клиенте Confluence DC
Метод `confluence.Client.doGet` (используемый в `FetchPage` и `FetchSpacePages`) MUST выполнять ограниченные повторные попытки (по умолчанию до 3 повторов сверх начального запроса) при получении HTTP `429 Too Many Requests` или HTTP `503 Service Unavailable`. Если ответ содержит валидный заголовок `Retry-After` (в целых секундах или формате HTTP-date RFC 9110), клиент SHALL выдерживать указанную паузу, ограниченную сверху параметром `MaxBackoff`; при отсутствии или некорректном значении `Retry-After` клиент MUST использовать экспоненциальный backoff с ограниченным джиттером. Перед каждой повторной попыткой тело предыдущего ответа MUST быть закрыто для переиспользования соединений. Неповторяемые коды `4xx` (`400`, `401`, `403`, `404`) MUST завершаться ошибкой на первой попытке без повторов. При отмене контекста (`ctx.Done()`) во время ожидания backoff клиент MUST немедленно прервать ожидание, освободить таймер и вернуть `ctx.Err()`. Тексты ошибок MUST NOT содержать сырые учетные данные Confluence или сырое тело ответа.

#### Scenario: Восстановление после временных HTTP 429 с Retry-After и HTTP 503
- **GIVEN** сервер Confluence DC отвечает на первый запрос HTTP `429` с заголовком `Retry-After`, на второй запрос HTTP `503` без `Retry-After`, а на третий запрос возвращает HTTP `200` с валидным JSON страницы
- **WHEN** вызывается `FetchPage` или `FetchSpacePages` в рамках `confluence.Sync`
- **THEN** клиент выполняет 3 попытки с учетом `Retry-After` и backoff и успешно возвращает страницу
- **AND** синхронизация завершается без ошибки и сохраняет материал в PostgreSQL

#### Scenario: Немедленный отказ без ретраев при HTTP 401 и 404
- **GIVEN** сервер Confluence DC возвращает HTTP `401` или HTTP `404`
- **WHEN** вызывается `FetchPage` или `FetchSpacePages`
- **THEN** выполняется ровно 1 HTTP-запрос без повторных попыток
- **AND** возвращается санитизированная ошибка с кодом HTTP статуса без раскрытия учетных данных

#### Scenario: Немедленное прерывание backoff при отмене контекста
- **GIVEN** сервер Confluence DC возвращает HTTP `429` с длительной задержкой `Retry-After`
- **WHEN** переданный `context.Context` отменяется во время ожидания перед следующей попыткой
- **THEN** `doGet` немедленно завершается с `context.Canceled` (или `context.DeadlineExceeded`) без выполнения следующей попытки

### Requirement: Общий механизм публикации отложенных намерений OpenViking (PublishPendingIntents)
Пакет `internal/sources` SHALL предоставлять общую функцию `PublishPendingIntents`, используемую индексаторами `internal/sources/git` и `internal/sources/confluence` вместо дублирующихся циклов публикации `pendingPubs`. Если `ov == nil` или список отложенных намерений пуст, `PublishPendingIntents` MUST завершаться без ошибок и без обращений к `store.Repository` и `openviking.Publisher`. Если `ov` реализует `openviking.BatchPublisher`, функция MUST публиковать все намерения одним вызовом `BatchPutResources(ctx, "viking://resources", items)` и помечать каждое намерение как `PublicationConfirmed` при успехе либо все намерения батча как `PublicationDegraded` с санитизированной причиной `"remote publication failed (outcome unknown)"` при сбое. Если `ov` реализует только `openviking.Publisher`, функция MUST публиковать намерения последовательно через `PutResource`, помечая подтвержденные элементы `PublicationConfirmed`; при сбое на элементе `i` функция MUST пометить элемент `i` как `PublicationDegraded`, сохранить подтвержденный статус элементов `0..i-1`, оставить незапущенные элементы `i+1..n-1` в статусе `PublicationPending` для последующего подбора `jobs.ReconcilePendingPublications` и вернуть ошибку вместе с числом успешно опубликованных записей.

#### Scenario: Пакетная публикация намерений в git и confluence через общий PublishPendingIntents
- **GIVEN** `ov` реализует `openviking.BatchPublisher`, а `gitsource.Sync` и `confluence.Sync` зафиксировали новые версии материалов с намерениями в статусе `PublicationPending`
- **WHEN** каждый индексатор вызывает `sources.PublishPendingIntents`
- **THEN** публикация выполняется через `BatchPutResources` с корнем `"viking://resources"`
- **AND** все намерения переходят в статус `PublicationConfirmed`, а возвращенный `PublishResult` отражает фактическое число опубликованных ресурсов и `UsedBatch == true`

#### Scenario: Сбой пакетной публикации переводит все намерения батча в degraded
- **GIVEN** `ov` реализует `openviking.BatchPublisher` и возвращает ошибку из `BatchPutResources` для батча из двух намерений
- **WHEN** вызывается `sources.PublishPendingIntents`
- **THEN** оба намерения в `store.Repository` помечаются статусом `PublicationDegraded` с причиной `"remote publication failed (outcome unknown)"`
- **AND** `PublishPendingIntents` возвращает ошибку, а `jobs.ReconcilePendingPublications` может впоследствии повторно опубликовать и подтвердить эти намерения

#### Scenario: Частичный сбой последовательного fallback сохраняет границы статусов намерений
- **GIVEN** `ov` реализует только `openviking.Publisher` (без `BatchPublisher`), список содержит 3 отложенных намерения, и `PutResource` завершается успешно для 1-го элемента, но возвращает ошибку на 2-м элементе
- **WHEN** вызывается `sources.PublishPendingIntents`
- **THEN** 1-е намерение получает статус `PublicationConfirmed`, 2-е -- `PublicationDegraded`, а 3-е остается `PublicationPending`
- **AND** возвращаются `PublishedCount == 1`, `UsedBatch == false` и ошибка от 2-го элемента

#### Scenario: Пустой список намерений или nil Publisher обрабатываются как no-op
- **GIVEN** `ov == nil` либо список `pending` пуст
- **WHEN** вызывается `sources.PublishPendingIntents`
- **THEN** функция возвращает `PublishResult{PublishedCount: 0}, nil` без вызовов `ov` и без мутаций в `store.Repository`

# Capability: team-context-hub

## Requirements

### Requirement: Синхронизация Git-репозиториев и обнаружение спецификаций
`control-plane` SHALL синхронизировать зарегистрированные Git-репозитории с использованием нативного CLI `git` и периодических уникальных задач River, фиксируя точное происхождение (`repo`, `branch`, `path` и `commit_sha`) для каждого файла из белого списка и обнаруживая пакеты OpenSpec в каталоге `openspec/`.

#### Scenario: Новый коммит Git обновляет спецификацию и порождает событие дрейфа
- **GIVEN** зарегистрированный Git-источник, содержащий `openspec/specs/auth/spec.md` с утвержденным `spec_sha256`
- **WHEN** новый коммит изменяет `openspec/specs/auth/spec.md` и выполняется задача синхронизации Git в River
- **THEN** `control-plane` сохраняет новый blob и `material_version` с точным `commit_sha`, публикует обновленный Markdown в `viking://resources/specs/auth/`, обновляет ревизию спецификации и добавляет событие `spec.updated` в таблицу PostgreSQL `events`, запуская `pg_notify`

#### Scenario: Конкурентные запросы синхронизации дедуплицируются
- **GIVEN** задача синхронизации Git уже стоит в очереди или выполняется для репозитория `service-a`
- **WHEN** запрашивается еще одна синхронизация через `POST /api/v1/sources/sync` или по периодическому расписанию
- **THEN** ограничения уникальности River предотвращают дублирующееся параллельное выполнение для `service-a`

### Requirement: Синхронизация с Confluence Data Center
`control-plane` SHALL синхронизировать настроенные пространства или корневые страницы Confluence Data Center с использованием внутренних HTTPS URL, аутентификации PAT или Basic, опциональных пользовательских CA-сертификатов и преобразования `body.view` в GitHub Flavored Markdown с помощью `html-to-markdown/v2`.

#### Scenario: Обновление страницы Confluence DC синхронизируется с происхождением версии
- **GIVEN** источник Confluence Data Center, настроенный с аутентификацией PAT и пользовательским CA-бандлом
- **WHEN** страница `12345` переходит с версии `4` на версию `5`
- **THEN** `control-plane` загружает `body.view`, преобразует его в Markdown с сохранением таблиц и блоков кода, записывает `page_id=12345` и `version=5` в `material_versions` и обновляет `viking://resources/confluence/<space>/12345.md`

#### Scenario: Недоступность Confluence DC сохраняет последний проверенный снимок
- **GIVEN** страница `12345` была синхронизирована ранее
- **WHEN** Confluence Data Center возвращает `503` или превышает таймаут при периодической синхронизации
- **THEN** `control-plane` записывает `last_error` в источнике без удаления и повреждения существующих `material_versions` или ресурсов OpenViking, а River повторяет попытку с backoff

### Requirement: Fail-Closed сканирование секретов и редактирование PII
Перед сохранением или публикацией любого синхронизированного документа или предложения в `viking://resources/` `control-plane` MUST просканировать содержимое с помощью `gitleaks/v8/detect` и замаскировать настроенные шаблоны PII (российские ИНН, ОГРН, СНИЛС, паспорт, 20-значный счет, банковская карта, email, телефон).

#### Scenario: Обнаруженный секрет блокирует загрузку в OpenViking
- **GIVEN** синхронизированный файл или предложение агента, содержащее приватный ключ или bearer API-токен
- **WHEN** `control-plane` проверяет полезную нагрузку перед загрузкой
- **THEN** загрузка завершается в режиме fail-closed, исходное содержимое НЕ записывается в OpenViking или `blobs`, а редактированное событие аудита фиксирует ID правила и путь источника без значения секрета

#### Scenario: PII маскируется до публикации
- **GIVEN** страница Confluence, содержащая 12-значный ИНН и адрес электронной почты
- **WHEN** `control-plane` загружает эту страницу
- **THEN** оба значения заменяются детерминированными плейсхолдерами редактирования в сохраненном Markdown и ресурсе OpenViking

### Requirement: Управление предложениями и явное утверждение по SHA-256
Агенты MUST NOT писать напрямую в общие пути `viking://resources/`. Подготовленные агентами выводы, решения или заметки spec-delta MUST поступать как предложения со статусом `pending` и попадать в `viking://resources/team/` только после того, как `admin` утвердит точный `sha256`.

#### Scenario: Агент предлагает командное решение через MCP, а admin утверждает точный хеш
- **GIVEN** аутентифицированный агент вызывает MCP-инструмент `sdd_propose_note`
- **WHEN** создается предложение с `blob_sha256 = H1`
- **THEN** оно НЕ отображается в `viking://resources/team/` до тех пор, пока `admin` не вызовет `POST /api/v1/proposals/{id}/approve` с `expected_sha256 = H1`, что публикует его в `viking://resources/team/decisions/` и порождает SSE-событие `context.updated`

#### Scenario: Утверждение с устаревшим хешем или ревизией отклоняется
- **GIVEN** спецификация или предложение, текущая ревизия или `sha256` которых отличается от переданных в запросе
- **WHEN** вызывается `POST /api/v1/specs/{slug}/approve` или `POST /api/v1/proposals/{id}/approve` с устаревшими значениями
- **THEN** `control-plane` возвращает HTTP `409 Conflict` с текущей ревизией и не вносит изменений в состояние

### Requirement: Постоянное воспроизведение SSE и многоролевой RBAC
`control-plane` SHALL предоставлять API по спецификации OpenAPI 3.1 (Huma v2), постоянный поток SSE (`huma/v2/sse` на `/api/v1/events`) и Streamable HTTP MCP (`/mcp`), обеспечивая токенную аутентификацию и ролевую модель RBAC `admin`/`member`/`viewer`.

#### Scenario: Переподключающийся клиент воспроизводит пропущенные события после перезапуска хаба
- **GIVEN** `control-plane` выпустил события `seq 1..10`, перезапустился и выпустил `seq 11..12`
- **WHEN** `harnessd` переподключается к `GET /api/v1/events` с заголовком `Last-Event-ID: 10`
- **THEN** `control-plane` воспроизводит события `11` и `12` по порядку из таблицы PostgreSQL `events` перед началом потоковой передачи живых обновлений `LISTEN/NOTIFY`

#### Scenario: Токен с ролью viewer блокируется на изменяющих эндпоинтах
- **GIVEN** актор с ролью `viewer`
- **WHEN** актор вызывает любой эндпоинт `POST`, `PUT`, `PATCH` или `DELETE` под `/api/v1/`
- **THEN** `control-plane` возвращает HTTP `403 Forbidden`

### Requirement: Поиск с комбинацией точных ID и русского FTS
`control-plane` SHALL обеспечивать поиск по активным материалам зон `confirmed` и `team`, объединяя ранжирование PostgreSQL Russian `tsvector` и сопоставление `pg_trgm` для точных идентификаторов (таких как `RISKINT-168` или slug спецификаций), исключая материалы со статусами `revoked` или `private`.

#### Scenario: Точный идентификатор тикета занимает первое место наряду с запросом на русском языке
- **GIVEN** активные материалы с упоминанием `RISKINT-168` и русскоязычных предметных терминов, а также материал со статусом `revoked`, содержащий `RISKINT-168`
- **WHEN** `member` выполняет запрос `GET /api/v1/search?q=RISKINT-168` или MCP `sdd_search_context`
- **THEN** возвращаются только активные авторизованные материалы с приоритетом точных совпадений идентификатора, а материал со статусом `revoked` исключается

### Requirement: Отклонение предложения с защитой конкурентности по точному SHA-256
`control-plane` SHALL предоставлять `POST /api/v1/proposals/{id}/reject`, позволяющий аутентифицированному `admin` отклонить предложение со статусом `pending` только при совпадении `expected_sha256` с текущим `blob_sha256` предложения, без публикации предложения в `materials` или OpenViking `viking://resources/team/`.

#### Scenario: Admin отклоняет ожидающее предложение по точному SHA-256
- **GIVEN** существует предложение со статусом `pending`, `id = P1` и `blob_sha256 = H1`
- **WHEN** `admin` вызывает `POST /api/v1/proposals/P1/reject` с `expected_sha256 = H1` и необязательным полем `reason`
- **THEN** `control-plane` переводит предложение в статус `rejected`, записывает `reviewed_by` и `reviewed_at`, ничего не публикует в OpenViking или `materials` и добавляет событие `proposal.rejected` в `events`

#### Scenario: Отклонение предложения с устаревшим SHA-256 или не-админом блокируется
- **GIVEN** существует предложение со статусом `pending`, `id = P1` и `blob_sha256 = H1`
- **WHEN** `member` или `viewer` вызывает `POST /api/v1/proposals/P1/reject`, ИЛИ `admin` передает `expected_sha256 = H2`
- **THEN** `control-plane` возвращает HTTP `403 Forbidden` для вызывающих без роли `admin` или HTTP `409 Conflict` при несовпадении хеша и оставляет предложение в статусе `pending`

### Requirement: Эндпоинты чтения для admissions и редактированной телеметрии аудита хуков
`control-plane` SHALL предоставлять аутентифицированные эндпоинты чтения `GET /api/v1/admissions` и `GET /api/v1/audit` с явным полем `audience` (`team` или `restricted`) в `audit_events` и фильтрацией ACL на уровне SQL/store ДО `LIMIT`. Актор без роли `admin` MUST видеть только события с `audience = 'team'` и собственные `restricted` события (`actor_id = viewer_actor_id`), а `EnforceACL` при пустом `ViewerActorID` MUST работать в режиме fail-closed. `GET /api/v1/audit` MUST NOT зависеть от строкового поиска `audience=restricted` в поле `reason`.

#### Scenario: SQL ACL на audit_events скрывает чужие restricted-события до LIMIT
- **GIVEN** в `audit_events` записано более 200 новых событий с `audience = 'restricted'` другого актора и 1 более старое событие с `audience = 'team'` или принадлежащее `dev-1`
- **WHEN** `dev-1` (роль `member`) вызывает `GET /api/v1/audit?limit=10`, а `admin` вызывает `GET /api/v1/audit?limit=10`
- **THEN** `dev-1` получает свое видимое событие без утечки чужих `restricted` записей, а `admin` видит все события; при `EnforceACL=true` и пустом `ViewerActorID` чужие `restricted` записи не возвращаются.

### Requirement: Надежное намерение публикации источника
`control-plane` SHALL атомарно фиксировать каждую проверенную, редактированную версию источника, связанную ревизию спецификации и логическое событие обновления, а также намерение публикации (publication intent). Повторные попытки MUST NOT дублировать логические версии или события. `control-plane` SHALL повторять незавершенную публикацию независимо от обнаружения изменений источника и периодически сверять текущую авторитетную версию. Без проверенного удаленного протокола условной записи он MUST NOT обещать, что более старая асинхронная запись не сможет временно перезаписать более новую. Он SHALL отображать очищенный от чувствительных данных статус публикации (`pending`, неизвестный или `degraded`) без утечки содержимого или учетных данных.

#### Scenario: Неизмененная версия восстанавливается после сбоя публикации
- **GIVEN** версия из Git или Confluence сохранена с ожидающей публикацией после сбоя OpenViking
- **WHEN** воркер повторяет попытку после восстановления, а версия источника не изменилась
- **THEN** очищенная сохраненная версия публикуется, и ее намерение помечается завершенным без создания дублирующей версии или логического события

#### Scenario: Задержавшаяся старая запись приходит после более новой публикации
- **GIVEN** версия A имеет неизвестный удаленный исход, а версия B является авторитетной и уже опубликована
- **WHEN** задержавшаяся удаленная запись A выполняется после B, после чего старые записи прекращаются и сверка продолжается при доступном сервисе
- **THEN** проекция в итоге сходится к B, любой неизвестный исход сообщается как `degraded`, и строгая удаленная изоляция (fencing) не заявляется без проверенной поддержки условной записи

#### Scenario: Транзакция завершается сбоем до коммита
- **GIVEN** принятое обновление источника изменяет спецификацию и имеет связанное событие обновления и намерение публикации
- **WHEN** транзакция базы данных завершается сбоем до коммита и обновление повторяется
- **THEN** из неудавшейся попытки не видна ни одна частичная ревизия, событие или намерение, а повторная попытка фиксирует ровно по одному экземпляру каждого логического эффекта

#### Scenario: Сканирование секретов остается fail-closed при повторе
- **GIVEN** полезная нагрузка источника содержит обнаруженный секрет или не может быть просканирована
- **WHEN** предпринимается попытка синхронизации или публикации
- **THEN** исходная полезная нагрузка не сохраняется и не публикуется, а очищенный статус ошибки не содержит секрета

### Requirement: Владение каноническим URI
`control-plane` SHALL сохранять ровно одного владельца для каждого канонического URI ресурса, определяемого по источнику и идентификатору внешнего документа. Конфликтующие заявки MUST отклоняться и фиксироваться в отчете без изменения владельца или проекции. Передача владения MUST быть явной и административной, атомарно выбирать новую авторитетную версию и ставить сверку в очередь; одно лишь исчезновение документа MUST NOT передавать владение.

#### Scenario: Два источника претендуют на один URI
- **GIVEN** источник A владеет каноническим URI, а источник B разрешает другой документ в тот же URI
- **WHEN** источник B синхронизируется или запускается пересборка проекции
- **THEN** конфликтующая заявка B отклоняется и фиксируется в отчете без замены владения или проекции A

#### Scenario: Явная передача владения
- **GIVEN** администратор явно передает URI от A к B
- **WHEN** транзакция передачи фиксируется
- **THEN** B становится владельцем со своей выбранной авторитетной версией, а сверка надежно ставится в очередь без возможности для A неявно вернуть владение URI

### Requirement: Надежное планирование синхронизации источников
Периодический fanout и запросы синхронизации источников SHALL сообщать об ошибках постановки в очередь или синхронного выполнения, а не завершаться молчаливым успехом. Fanout SHALL пытаться обработать каждый включенный источник, возвращать ошибку при любой неудачной постановке в очередь и допускать повторную попытку без дублирующихся параллельных задач для источников. Регистрация источника с флагом `sync_now` SHALL сообщать о сбое планирования, одновременно давая понять, что сама регистрация уже могла быть сохранена.

#### Scenario: Частичный сбой fanout безопасно повторяется
- **GIVEN** три включенных источника и ошибка постановки в очередь для второго источника
- **WHEN** выполняется периодический fanout или запрос синхронизации всех источников
- **THEN** предпринимается попытка для всех трех источников, операция возвращает ошибку вместо полного успеха, а повторная попытка планирует неудавшийся источник без дублирующихся параллельных задач для уже принятых источников

#### Scenario: Регистрация успешна, но немедленная синхронизация не удалась
- **GIVEN** валидная регистрация источника с включенным `sync_now`
- **WHEN** сохранение проходит успешно, но постановка в очередь завершается ошибкой
- **THEN** API возвращает неуспешный ответ с указанием, что источник уже мог быть сохранен и именованную синхронизацию можно безопасно повторить

### Requirement: Версионированный идемпотентный прием пакетов аудита
Аутентифицированный пакетный протокол `audit.v1` SHALL привязывать стабильные идентификаторы продюсеров к авторизованным принципалам и выполнять дедупликацию по продюсеру и ID события с проверкой канонического хеша полезной нагрузки. `control-plane` SHALL атомарно фиксировать весь пакет и возвращать версионированное подтверждение, сопоставляющее продюсера, пакет и каждый ID события с хешем полезной нагрузки, только после коммита. Повторное использование ID с другой полезной нагрузкой MUST отклонять весь пакет. Записи аудита MUST NOT содержать исходные промпты, учетные данные, PII или содержимое файлов.

#### Scenario: Клиент повторяет отправку после потери подтверждения
- **GIVEN** пакет аудита зафиксирован в БД, но его HTTP-ответ потерян
- **WHEN** тот же продюсер повторяет отправку с теми же ID событий и полезными нагрузками
- **THEN** сервер возвращает совпадающее подтверждение `audit.v1`, и для каждой пары продюсера и ID события существует ровно одна запись

#### Scenario: Конфликтующая полезная нагрузка аудита
- **GIVEN** продюсер уже зафиксировал ID события, и пакет повторно использует этот ID с другим содержимым
- **WHEN** пакет отправляется на сервер
- **THEN** сервер возвращает конфликт и не фиксирует и не подтверждает ни одной записи из пакета

#### Scenario: Разные продюсеры используют один и тот же ID события
- **GIVEN** два аутентифицированных и авторизованных продюсера независимо используют одинаковый ID события с разными полезными нагрузками
- **WHEN** каждый отправляет собственный валидный пакет
- **THEN** обе записи сохраняются под соответствующими идентификаторами продюсеров без коллизии

#### Scenario: Сбой сохранения пакета
- **GIVEN** база данных не может зафиксировать пакет аудита
- **WHEN** вызывается пакетный эндпоинт
- **THEN** он возвращает неуспешный ответ, и частичный пакет не подтверждается

### Requirement: Сигнализация пробелов удержания при воспроизведении
Все продюсеры потоковых событий и процессы записи состояния, представленного в снимках, SHALL сериализовать назначение курсоров событий и видимость коммитов с помощью транзакционной блокировки упорядочивания, удерживаемой до коммита или отката, либо эквивалентно проверенной безопасной отметки (watermark). Один лишь порядок выделения `BIGSERIAL` MUST NOT использоваться как порядок коммита. SSE-эндпоинт SHALL указывать эпоху своего потока и проверять эпоху клиента и `Last-Event-ID` относительно надежной границы удержания истории перед воспроизведением. Устаревший курсор или другая эпоха MUST приводить к машиночитаемому ответу HTTP `409` о пробеле или сбросе до начала потоковой передачи. Воспроизведение и переход к живому потоку SHALL предотвращать гонки удержания или уведомлений, способные незаметно пропустить сохраненные события; одни лишь числовые пропуски в последовательности MUST NOT рассматриваться как свидетельство потери событий.

#### Scenario: Параллельные транзакции фиксируются в обратном порядке выделения
- **GIVEN** транзакция A начинает обновление, порождающее событие, и приостанавливается перед коммитом, пока транзакция B пытается выполнить другое обновление
- **WHEN** B фиксируется раньше, чем A иначе стала бы видимой
- **THEN** механизм упорядочивания не дает клиенту продвинуться дальше невидимого зафиксированного события, и оба зафиксированных обновления в итоге воспроизводятся в безопасном порядке курсоров

#### Scenario: Курсор предшествует сохраненной истории
- **GIVEN** сохраненный курсор старше границы удержания потока
- **WHEN** клиент переподключается с этим курсором и эпохой
- **THEN** сервер возвращает HTTP `409` с `replay_gap`, текущей эпохой и границей вместо запуска неполного потока

### Requirement: Согласованный снимок восстановления и аренда удержания
`control-plane` SHALL предоставлять аутентифицированный версионированный снимок `recovery.v1` и пагинированный сетевой контракт, описанный в `design.md`, содержащий полное авторизованное состояние контекста и спецификаций, удаления, эпоху потока и курсор для того же видимого на момент коммита префикса. Он SHALL удерживать события после этого курсора в рамках ограниченной продлеваемой аренды (lease) до валидированного перехода к воспроизведению SSE. Истекшие или недействительные аренды, сбросы и некорректная пагинация MUST завершаться явной ошибкой без выдачи смешанного снимка или неполного воспроизведения.

#### Scenario: Изменение данных во время восстановления по снимку
- **GIVEN** снимок восстановления снят на курсоре C, и обновление источника фиксируется после C, пока клиент загружает его страницы
- **WHEN** клиент завершает загрузку снимка и запускает воспроизведение в рамках действующей аренды
- **THEN** все страницы представляют один и тот же префикс на момент C, а более позднее обновление воспроизводится после C без потерь

#### Scenario: Истечение аренды восстановления
- **GIVEN** аренда снимка восстановления истекает до того, как клиент запускает воспроизведение
- **WHEN** клиент запрашивает следующую страницу, продление или переход к воспроизведению
- **THEN** сервер возвращает явную ошибку истечения восстановления вместо выдачи смешанного состояния или неполного воспроизведения

#### Scenario: Несмежные последовательности остаются валидными
- **GIVEN** воспроизведение содержит возрастающие ID событий с пропусками, вызванными откатами транзакций
- **WHEN** клиент переподключается с сохраненного курсора
- **THEN** сервер воспроизводит все сохраненные подходящие события по порядку, не сообщая о пробеле только из-за числового скачка

### Requirement: Командный реестр задач в PostgreSQL и Huma API с оптимистичной конкурентностью
`control-plane` SHALL предоставлять эндпоинты `GET /api/v1/tasks`, `POST /api/v1/tasks`, `GET /api/v1/tasks/{id}`, `PATCH /api/v1/tasks/{id}` и `GET /api/v1/actors` поверх таблицы PostgreSQL `tasks` (миграция `00005_team_tasks_and_web_sessions.sql`), поддерживая статусы (`todo`, `in_progress`, `in_review`, `done`, `archived`), SDD-фазы (`spec`, `implement`, `review`), привязку к актору-исполнителю, спецификации (`spec_id`), `task_material_pins` и дополнительным URI `viking://resources/...`, а также публикуя события `task.created`, `task.updated` и `task.pins_updated` в поток `events`. `GET /api/v1/actors` MUST NOT возвращать `token_hash` или сырые токены.

#### Scenario: Участник создает командную задачу и обновляет ее с проверкой expected_revision
- **GIVEN** аутентифицированный актор с ролью `member` или `admin` и зарегистрированная спецификация `auth`
- **WHEN** актор вызывает `POST /api/v1/tasks` с заголовком, `ticket_key = RISKINT-169`, `spec_id`, `pinned_uris = ["viking://resources/specs/auth/spec.md"]`, а затем вызывает `PATCH /api/v1/tasks/{id}` с `expected_revision = 1` и `status = in_progress`
- **THEN** `control-plane` сохраняет задачу с `revision = 1`, инкрементирует ее до `revision = 2` при обновлении, публикует события `task.created` и `task.updated` в `events`, а `GET /api/v1/tasks/{id}` возвращает актуальную карточку вместе с пинами и связанными предложениями

#### Scenario: Конкурентное обновление задачи с устаревшей ревизией отклоняется с 409 Conflict
- **GIVEN** задача существует с `revision = 2`
- **WHEN** актор вызывает `PATCH /api/v1/tasks/{id}` с `expected_revision = 1`
- **THEN** `control-plane` возвращает HTTP `409 Conflict` с актуальным значением `revision = 2` и не изменяет состояние задачи

#### Scenario: Попытка закрепить запрещенный URI или мутировать задачу с ролью viewer отклоняется
- **GIVEN** актор с ролью `viewer` или актор с ролью `member`, передающий `pinned_uris = ["viking://user/admin/memories/secret.md"]`
- **WHEN** выполняется `POST /api/v1/tasks` или `PATCH /api/v1/tasks/{id}`
- **THEN** `control-plane` возвращает HTTP `403 Forbidden` для роли `viewer` и HTTP `400 Bad Request` / `422 Unprocessable Entity` для URI вне префикса `viking://resources/`

#### Scenario: Список акторов не раскрывает хеши токенов
- **GIVEN** в базе данных зарегистрированы активные акторы с `token_hash`
- **WHEN** аутентифицированный актор вызывает `GET /api/v1/actors`
- **THEN** `control-plane` возвращает HTTP `200 OK` со списком `{id, name, role, active}` и не включает поле `token_hash` в ответ

### Requirement: Браузерные HttpOnly-cookie сессии с защитой от CSRF и сохранением RBAC
`control-plane` SHALL предоставлять `POST /api/v1/auth/session` и `DELETE /api/v1/auth/session` для обмена существующего токена актора на серверную сессию `web_sessions` (в БД хранится только `SHA-256` хеш токена сессии), устанавливая cookie `sdd_session` с флагами `HttpOnly`, `SameSite=Lax`, `Path=/` (и `Secure` для HTTPS). При аутентификации через cookie `sdd_session` любой изменяющий запрос (`POST`, `PUT`, `PATCH`, `DELETE`, кроме `POST /api/v1/auth/session`) MUST проверять заголовок `X-CSRF-Token` константным по времени сравнением и возвращать HTTP `403 Forbidden` при его отсутствии или несовпадении, сохраняя полную обратную совместимость для клиентов `Authorization: Bearer` и `X-Workspace-Token`.

#### Scenario: Обмен токена на HttpOnly-cookie сессию и доступ к API и SSE recovery.v1
- **GIVEN** активный актор с валидным bearer-токеном
- **WHEN** браузер отправляет `POST /api/v1/auth/session` с этим токеном, а затем вызывает `GET /api/v1/me` и `GET /api/v1/events?once=true` с полученной cookie `sdd_session` и заголовком `Recovery-Version: recovery.v1`
- **THEN** `POST /api/v1/auth/session` возвращает HTTP `200 OK`, устанавливает `Set-Cookie: sdd_session=...; Path=/; HttpOnly; SameSite=Lax`, возвращает `{actor, csrf_token, expires_at}` без сырого bearer-токена, а `GET /api/v1/me` и `GET /api/v1/events` успешно аутентифицируют актора по cookie

#### Scenario: Изменяющий запрос по cookie без валидного X-CSRF-Token блокируется
- **GIVEN** браузер аутентифицирован через cookie `sdd_session` (без заголовков `Authorization` и `X-Workspace-Token`)
- **WHEN** выполняется `POST /api/v1/tasks` без заголовка `X-CSRF-Token` или с неверным значением
- **THEN** `control-plane` возвращает HTTP `403 Forbidden` и не создает задачу

#### Scenario: Выход из сессии отзывает cookie на сервере
- **GIVEN** активная браузерная сессия `sdd_session` с известным `csrf_token`
- **WHEN** браузер вызывает `DELETE /api/v1/auth/session` с валидным `X-CSRF-Token`, а затем повторяет `GET /api/v1/me` с той же cookie
- **THEN** сессия удаляется из `web_sessions`, cookie сбрасывается (`Max-Age=-1`), а повторный запрос `GET /api/v1/me` возвращает HTTP `401 Unauthorized`

### Requirement: Общая задача и основания работы
При открытии или создании командной задачи реестр SHALL сохранять постоянную идентичность в проекте и различать версионные источники, договоренности и открытые вопросы.

#### Scenario: Повторное открытие из другого checkout
- **GIVEN** аналитик связал постановку и ADR с задачей, указав версию, статус каждого документа и вопрос по требованию
- **WHEN** второй участник открывает тот же тикет в том же проекте из другого checkout
- **THEN** он видит ту же задачу и основания с их статусами и зависимостями; повтор создания не дублирует запись, одинаковый ключ другого проекта не смешивает задачи.

### Requirement: Версионное поручение и проверяемая приемка
При передаче работы реестр SHALL связывать поручение с родителем, исполнителем, версией требований, ожидаемым результатом и критерием приемки.

#### Scenario: Результат и решение принимающего
- **GIVEN** от утвержденной версии создано поручение с критерием
- **WHEN** исполнитель прикладывает результат и проверку
- **THEN** виден статус ожидания приемки; уполномоченный принимающий явно принимает результат или возвращает его с причиной. Родитель готов к закрытию после приемки всех обязательных результатов и разрешения блокирующих вопросов.

#### Scenario: Изменение требования
- **GIVEN** два принятых результата относятся к разным требованиям версии 1
- **WHEN** уполномоченный участник утверждает версию 2 с изменением или удалением одного требования
- **THEN** зависимые поручения с оставшимися требованиями получают отметку пересмотра по затронутым ключам. Если удалены все требования поручения, реестр автоматически снимает его при утверждении версии. Отчет сохраняет прежнюю приемку и причину изменения.

#### Scenario: Снятие поручения при удалении последнего требования
- **GIVEN** поручение связано только с требованиями, удаленными из новой версии
- **WHEN** принимающий утверждает эту версию
- **THEN** поручение снимается в той же операции, исчезает из активных поручений исполнителя и больше не блокирует готовность родителя. Черновик ничего не снимает. Сдачи и решения остаются в истории.

#### Scenario: Повтор операции и конфликт
- **GIVEN** поручение записано, ответ потерян, а другой участник изменил его ревизию
- **WHEN** агент повторяет тот же запрос либо пытается записать новую правку по старой ревизии
- **THEN** повтор возвращает исход операции без дубля, устаревшая правка получает конфликт без потери данных.

### Requirement: Сдача и редакции покрытых требований
При каждой сдаче реестр SHALL сохранять отдельный неизменяемый снимок результата, проверки, критерия поручения, версии спецификации и пар (ключ требования, смысловая редакция). Подтверждение человека SHALL ссылаться на показанную сдачу. Повтор одной операции SHALL возвращать первоначальный результат.

#### Scenario: Пересмотр части принятой работы
- **GIVEN** одна принятая сдача покрывает полный и частичный возврат
- **WHEN** владелец утверждает смысловое изменение условия частичного возврата или удаляет это требование
- **THEN** сводка показывает причину пересмотра только по частичному возврату и сохраняет исходную сдачу, критерий и решение. До разрешения пересмотра задача не готова к закрытию.

#### Scenario: Редакторское изменение
- **GIVEN** владелец видит изменения текста требования перед утверждением версии
- **WHEN** он явно подтверждает исправление формулировки как редакторское
- **THEN** новая версия сохраняет смысловую редакцию требования и действующее покрытие. Измененный текст без такой отметки получает новую смысловую редакцию при утверждении.

#### Scenario: Изменение во время приемки
- **GIVEN** принимающий видит сдачу и редакции покрытых требований
- **WHEN** до записи решения поступает новая сдача по поручению либо утверждается смысловое изменение или удаление покрытого требования
- **THEN** реестр атомарно отклоняет подтверждение старого снимка. Агент показывает, что изменилось, и запрашивает новое решение. Повторная сдача и прежние решения остаются различимы.

### Requirement: Изоляция серверных маршрутов страниц действий и ревью от Web SPA
`control-plane` SHALL register `/p/...` and `/review/...` directly on the HTTP router before the Web SPA fallback handler and reserve both prefixes in `isReservedBackendPath`, ensuring action pages and task decision review pages operate independently of whether `ui/web/dist` is built or mounted.

#### Scenario: Неизвестный маршрут под /p/ или /review/ не перехватывается Web SPA
- **GIVEN** `control-plane` со смонтированным каталогом `ui/web/dist`
- **WHEN** клиент запрашивает несуществующий путь `GET /p/00000000-0000-0000-0000-000000000000` или `GET /review/not-a-uuid`
- **THEN** сервер возвращает `404 Not Found` (или `400 Bad Request` для невалидного UUID), а не `index.html` Web SPA.

### Requirement: Recovery Lease Secrets MUST Be Hashed and Handoff Pin MUST Persist
Система MUST НЕ хранить открытые секреты в `recovery_leases.page_secret_hash` и MUST сохранять состояние `handoff_pinned` в БД на время передачи воспроизведения SSE.

#### Scenario: Recovery page token derives from lease token and hashed secret
- **GIVEN** клиент создает снимок восстановления `CreateRecoverySnapshot`
- **WHEN** запись сохраняется в `recovery_leases`
- **THEN** в `page_secret_hash` сохраняется только SHA-256 хеш (64 hex-символа), `page_token` валидируется только с исходным `lease_token`, а активный `ValidateRecoveryHandoff` выставляет `handoff_pinned = TRUE` до освобождения последнего пина

### Requirement: Fail-Closed Secret Scanning Across MCP and Republish Paths
Все пути записи и повторной публикации контента в `control-plane` (включая MCP `sdd_propose_note` и `POST /api/v1/sources/sync {republish_openviking: true}`) MUST выполнять fail-closed сканирование секретов и PII в заголовках и теле документа.

#### Scenario: MCP proposal rejects secret in title, masks PII, and fails closed on nil scanner
- **GIVEN** клиент вызывает MCP-инструмент `sdd_propose_note`
- **WHEN** заголовок `title` содержит секрет либо сканер недоступен (`nil`)
- **THEN** запрос отклоняется fail-closed без создания записи в `proposals`, а PII в чистом `title` маскируется перед сохранением

#### Scenario: Republish OpenViking and reconciler scan titles and bodies fail-closed and skip revoked materials
- **GIVEN** клиент вызывает `POST /api/v1/sources/sync` с `republish_openviking: true` или запускается реконсилятор
- **WHEN** сканер недоступен, материал отозван (`revoked`) или заголовок/тело содержит секрет
- **THEN** материал НЕ отправляется в `OV.PutResource`, а `republish_openviking` возвращает `503` или `422` без утечки секрета

### Requirement: Approved Proposals MUST Publish Through Authoritative URI Ownership
Утверждение командного предложения (`POST /api/v1/proposals/{id}/approve`) MUST фиксировать опубликованный командный материал через `CommitSourceVersion` (`uri_ownership` и `publication_intents`), чтобы периодический реконсилятор `ReconcileAuthoritativeProjections` поддерживал сходимость командных решений в OpenViking, при сохранении необратимости начатого подтверждения (`publishing` не допускает отклонения и не попадает в поиск до успешной записи в OpenViking).

#### Scenario: Proposal approval registers URI ownership for reconciliation
- **GIVEN** администратор утверждает `pending`-предложение через `POST /api/v1/proposals/{id}/approve`
- **WHEN** `OV.PutResource` завершается успешно
- **THEN** материал фиксируется через `CommitSourceVersion` с записью в `uri_ownership` и `publication_intents` (`confirmed`), и последующий `ReconcileAuthoritativeProjections` восстанавливает его в OpenViking при дрейфе проекции

### Requirement: UpsertSpec MUST Reset Approved Status When Content Changes
При обновлении существующей спецификации через `UpsertSpec` с изменившимся `current_sha256` система MUST сбрасывать `status` из `approved` в `draft` единообразно с `CommitSourceVersion`.

#### Scenario: Spec content change invalidates prior approval
- **GIVEN** спецификация `demo` имеет статус `approved` и `current_sha256 = sha1`
- **WHEN** вызывается `UpsertSpec` для `demo` с новым `current_sha256 = sha2`
- **THEN** статус спецификации сбрасывается в `draft`

### Requirement: Tasks MUST Support OpenSpec Change Slug Binding and Enforced Referential Integrity
Таблица `tasks` MUST поддерживать поле `change_slug` для привязки 1:1 к изменению `openspec/changes/<slug>` и фильтрации через `GET /api/v1/tasks?change_slug=<slug>`, а таблицы `task_material_pins` и `proposals` MUST обеспечивать ссылочную целостность через внешние ключи на `tasks(id)`.

#### Scenario: Create, filter, and patch task by change_slug
- **GIVEN** актор создает задачу через `POST /api/v1/tasks` с `change_slug: "demo-feature"`
- **WHEN** клиент запрашивает `GET /api/v1/tasks?change_slug=demo-feature` и обновляет `phase`/`status` через `PATCH /api/v1/tasks/{id}`
- **THEN** задача находится по `change_slug`, а `PATCH` атомарно обновляет `phase`, `status` и `revision`

### Requirement: Единый интерфейс store.Repository с обязательной поддержкой ReliabilityRepository
`store.Repository` SHALL встраивать `ReliabilityRepository` как обязательную часть контракта хранилища (реализованную и в `PGStore`, и в `MemoryStore`). `control-plane`, синхронизаторы источников и фоновые воркеры MUST всегда использовать надежные пути (`CommitSourceVersion`, `audit.v1`, `recovery.v1` SSE) без мертвых fallback-веток на legacy `UpsertMaterial`, legacy `POST /api/v1/audit/batch` или неверсионированный SSE-поток.

#### Scenario: Все маршруты надежности активны без fallback-веток
- **GIVEN** `control-plane` запущен поверх любого валидного `store.Repository` (`MemoryStore` или `PGStore`)
- **WHEN** клиент обращается к `GET /api/v1/events` (`Recovery-Version: recovery.v1`), `POST /api/v1/audit/batch` (`audit.v1`) и утверждению предложения через `CommitSourceVersion`
- **THEN** все операции выполняются через единый надежный путь без 501-заглушек и без устаревших fallback-обработчиков.

### Requirement: Разделение Principal и Executor в middleware, proposals и запрет подписания L2/L3 решений агентом
`control-plane` SHALL resolve a strict `ExecutorIdentity` (`human`, `agent`, `system`) alongside the authenticated `Principal` on every API and `/mcp` request, SHALL treat `/mcp` and any Bearer request with `X-Executor-Kind: agent` or non-empty `X-Agent-Kind` (fail-closed even when `X-Executor-Kind: human` conflicts with a non-empty `X-Agent-Kind`) as `executor=agent`, SHALL persist `author_kind` and `author_agent` on `proposals`, and SHALL reject `executor=agent` calls to `POST /api/v1/proposals/{id}/approve`, `POST /api/v1/proposals/{id}/reject`, and `POST /api/v1/specs/{slug}/approve` with `403 Forbidden` while allowing human `admin` calls via cookie session or non-agent CLI.

#### Scenario: Агент с токеном администратора получает 403 при попытке утвердить proposal или spec
- **GIVEN** `pending` предложение `P1` и черновик спецификации `S1`, а запрос выполняется по Bearer-токену `admin` с заголовком `X-Executor-Kind: agent` или `X-Agent-Kind: codex` (включая конфликтный заголовок `X-Executor-Kind: human` при `X-Agent-Kind: codex`)
- **WHEN** вызываются `POST /api/v1/proposals/P1/approve`, `POST /api/v1/proposals/P1/reject` или `POST /api/v1/specs/S1/approve`
- **THEN** `control-plane` возвращает `403 Forbidden` без изменения состояния `P1` и `S1`, тогда как вызов `admin` без агентских заголовков (или через cookie-сессию) с точным SHA-256 выполняется успешно.

#### Scenario: Предложение от агента через API или MCP сохраняет author_kind и author_agent и отображается в /proposals
- **GIVEN** агент вызывает `POST /api/v1/proposals` с `X-Agent-Kind: agy` или MCP-инструмент `sdd_propose_note`
- **WHEN** администратор открывает `GET /proposals` или `GET /api/v1/proposals`
- **THEN** предложение хранит `author_kind=agent` и `author_agent` (`agy` или `mcp`), а `/proposals` отображает имя автора с бейджем агента.

### Requirement: Параллельно-безопасные миграции базы данных Goose с поддержкой несмежных версий
`store.RunMigrations` SHALL invoke Goose with `goose.WithAllowMissing()` so that timestamp-versioned migrations (`YYYYMMDDHHMMSS_<slug>.sql`) authored on parallel branches can be merged and applied in any order without sequential numbering collisions, while keeping all existing `00001`--`00013` migrations intact.

#### Scenario: Применение timestamp-миграции поверх 00001--00013 с goose.WithAllowMissing
- **GIVEN** база данных PostgreSQL 17 со схемой `00001`--`00013` и новая миграция `20261207180000_actor_executor_identity.sql`
- **WHEN** вызывается `store.RunMigrations`
- **THEN** все миграции применяются успешно без ошибки `missing migration`, колонки идентичности доступны в `action_pages`, `task_messages` и `proposals`, а откат `Down` корректно удаляет добавленные колонки.

### Requirement: Управление владениями worktree `agent_leases` с TTL, конфликтами и защищенным takeover
`control-plane` SHALL persist active agent worktree leases in `agent_leases` keyed by logical `worktree_key` (without storing raw host filesystem paths), SHALL expose `POST /api/v1/leases/heartbeat`, `POST /api/v1/leases/takeover`, `POST /api/v1/leases/release`, and `GET /api/v1/leases`, SHALL return `409 Conflict` with the current holder when another active unexpired session holds `worktree_key`, SHALL restrict `takeover` and `release` to the same `actor_id` or `RoleAdmin` (denying unrelated `member` and `viewer` actors with `403 Forbidden`), and SHALL emit metadata-only `agent_lease.updated` SSE events and `audit_events` on `takeover` and `release`.

#### Scenario: Конфликт двух параллельных сессий на одном worktree и безопасный takeover
- **GIVEN** активный lease `dev-1` (`agent_kind=agy`, `session_id=sess-1`) на `worktree_key=sdd-harness/feat-w2` с неистекшим TTL
- **WHEN** вторая сессия `dev-1` (`agent_kind=codex`, `session_id=sess-2`) вызывает `POST /api/v1/leases/heartbeat`, затем чужой `dev-2` вызывает `POST /api/v1/leases/takeover`, а затем `dev-1` (`sess-2`) вызывает `POST /api/v1/leases/takeover`
- **THEN** `heartbeat` от `sess-2` возвращает `409 Conflict` с держателем `sess-1`, `takeover` от `dev-2` отклоняется с `403 Forbidden`, а `takeover` от `dev-1` (`sess-2`) атомарно передает lease, записывает событие в `audit_events` и публикует metadata-only SSE `agent_lease.updated`.

### Requirement: Схема хранения gate_level, annotations_json и status_note с паритетом PGStore и MemoryStore
Control-plane MUST хранить `action_pages.gate_level` (`L1|L2|L3`, по умолчанию `L2`), `action_pages.annotations_json` (JSONB) и поддерживать `task_messages.kind = 'status_note'` (неблокирующее L0-уведомление, не генерирующее пробуждающее SSE-событие) в PostgreSQL (`20261207200000_tiered_gates_and_annotations.sql` с `Up` и `Down` + `schema.sql`) и `MemoryStore`, а также сохранять `Annotations` в `WorkflowEvent` для решений `/r/{id}` и `/workflow/decision`.

#### Scenario: Паритет хранения, фильтрации и обратимость миграции PostgreSQL
- GIVEN применена миграция `20261207200000_tiered_gates_and_annotations.sql`
- WHEN создаются `ActionPage` с `gate_level=L1|L2|L3`, фиксируется ответ с `annotations[]`, отправляется `task_messages` с `kind=status_note` и записывается `WorkflowEvent` с `annotations[]`
- THEN `PGStore` и `MemoryStore` возвращают идентичные поля, фильтрация по `gate_level` работает корректно, `ComputeContentSHA256` сохраняет обратную совместимость для дефолтного `L2`, `status_note` не эмитит пробуждающее SSE-событие, а `goose Down` и повторный `RunMigrations` выполняются без ошибок

### Requirement: Управление мейнтейнерами возможностей (MAINTAINERS) с проверкой human-only на мутации
The system SHALL expose read-only `GET /api/v1/maintainers` and `GET /api/v1/maintainers/resolve` for authenticated actors and agents, and SHALL enforce `RoleAdmin` together with human executor identity (`requireHumanExecutor`) on `PUT /api/v1/maintainers/{capability}` and `DELETE /api/v1/maintainers/{capability}`, with full parity between `PGStore` and `MemoryStore` and metadata-only `audit_events` logging.

#### Scenario: Администратор-человек назначает, просматривает и удаляет мейнтейнера, а агент получает 403 на мутации
- **GIVEN** в `control-plane` зарегистрированы активные участники `admin-1` (`admin`) и `dev-2` (`developer`)
- **WHEN** `admin-1` с человеческим исполнителем вызывает `PUT /api/v1/maintainers/action-pages` с `reviewer_actor_id=dev-2`, затем агент вызывает `GET /api/v1/maintainers` и пытается вызвать `PUT` или `DELETE /api/v1/maintainers/action-pages`
- **THEN** `PUT` и `DELETE` от человека-администратора выполняются успешно и пишут `audit_events`, `GET /api/v1/maintainers` возвращает актуальный список мейнтейнеров, а попытка мутации от агентского исполнителя отклоняется со статусом `403 Forbidden`

### Requirement: Хранилище и жизненный цикл task_handoffs с атомарным переводом владения
The system SHALL persist `task_handoffs` via reversible timestamp migration `20261207210000_handoff_and_delegation.sql` (Up and Down) and `schema.sql` with parity across `PGStore` and `MemoryStore`, enforcing transitions `open -> accepted -> completed` and `open -> declined`, atomically transferring `tasks.assignee_actor_id` (and bumping `tasks.revision`) on `accept`, and safely transferring or releasing the previous owner's `agent_lease` when `transfer_lease=true` without modifying active leases owned by unrelated third parties.

#### Scenario: Принятие handoff атомарно переводит assignee задачи и освобождает/передает аренду прежнего владельца
- **GIVEN** задача назначена на `dev-1`, активная аренда `agent_leases` на `wt-1` принадлежит `dev-1`, и создан открытый `handoff` на `dev-2` с `worktree_key=wt-1` и `transfer_lease=true`
- **WHEN** `dev-2` вызывает `POST /api/v1/handoffs/{id}/accept`, а затем пытается повторно принять или отклонить тот же `handoff`
- **THEN** `handoff` переходит в статус `accepted`, `tasks.assignee_actor_id` атомарно становится `dev-2` с увеличенным `revision`, аренда `dev-1` на `wt-1` передается принимающей сессии либо освобождается, а повторный невалидный переход возвращает `409 Conflict`

#### Scenario: Отклонение handoff сохраняет прежнего владельца и аренду
- **GIVEN** создан открытый `handoff` от `dev-1` к `dev-2` с `transfer_lease=true`
- **WHEN** `dev-2` вызывает `POST /api/v1/handoffs/{id}/decline`
- **THEN** `handoff` переходит в статус `declined`, а `tasks.assignee_actor_id` и `agent_leases` остаются без изменений

### Requirement: Ограниченный меж-агентный consult и черновик ответа draft_answer
The system SHALL extend `task_messages` with kinds `consult` and `draft_answer` and columns `hop_count`, `delegation_root_id`, and `action_page_id`, enforcing `max_hops = 2`, cycle rejection, self-consult rejection, and a dedicated hourly consult quota (`10/hour`) for `consult` without modifying task ownership or leases, and automatically creating a linked `L2` `signoff` ActionPage in the resolved human signer's `/inbox` for `draft_answer`.

#### Scenario: Цепочка consult ограничена 2 шагами, защищена от циклов и имеет часовую квоту
- **GIVEN** агент `dev-1` отправляет `consult` к `dev-2` (`hop_count=1`), а `dev-2` пересылает `consult` к `dev-3` (`hop_count=2`)
- **WHEN** `dev-3` пытается создать третий `consult` по той же цепочке или вернуть `consult` обратно на `dev-1`
- **THEN** запрос отклоняется fail-closed со статусом `422 Unprocessable Entity` (превышение `max_hops=2` или обнаружение цикла), а превышение часовой квоты `consult` возвращает `429 Too Many Requests`

#### Scenario: draft_answer создает L2 ActionPage для подписи мейнтейнером и не может быть подписан агентом
- **GIVEN** для возможности `action-pages` назначен мейнтейнер `dev-2`, а агент отправляет `POST /api/v1/tasks/{id}/messages` с `kind=draft_answer` и `capability=action-pages`
- **WHEN** сообщение проходит fail-closed проверку секретов и сохраняется
- **THEN** система создает `L2` ActionPage (`kind=signoff`, `recipient_actor_id=dev-2`), связывает `task_messages.action_page_id` с этой страницей, возвращает `action_page_id` и `action_page_url`, а попытка агента ответить на страницу отклоняется со статусом `403 Forbidden`

<<<<<<< HEAD

### Requirement: Типизированный адаптер OpenViking поверх официального Go SDK с отказоустойчивостью
When `control-plane` communicates with OpenViking, `internal/openviking` SHALL wrap `github.com/volcengine/OpenViking/sdk/go` behind narrow domain interfaces (`Publisher`, `Searcher`, `SkillPublisher`, `TieredReader`, `Deleter`, `RelationManager`, `Browser`, `SyncWaiter`) without leaking SDK types into other packages or adding dependencies to `cmd/harness-hook`, SHALL propagate request-scoped `RequestID` via `WithOptions`, SHALL enforce per-operation timeouts, `409 path_busy` exponential backoff with jitter, idempotent `404` handling on `Rm`, a fast-fail circuit breaker for read operations, and fail-closed `viking://resources/` URI validation on all mutating calls.

#### Scenario: Повторные попытки при 409 path_busy и идемпотентное удаление Rm
- **GIVEN** OpenViking возвращает `409 Conflict` (`path_busy`) на первые две попытки `PutResource` или `Rm`, а при повторном `Rm` возвращает `404 Not Found`
- **WHEN** `control-plane` вызывает `PutResource` и `Rm` для валидного URI под `viking://resources/`
- **THEN** клиент повторяет запрос с экспоненциальной задержкой и jitter до успеха, `Rm` трактует `404 Not Found` как успешное идемпотентное удаление (`nil`), а тексты ошибок не содержат сырого тела документа или `APIKey`.

#### Scenario: Fast-fail circuit breaker при деградации OpenViking
- **GIVEN** OpenViking недоступен или превышает таймаут чтения подряд заданное число раз
- **WHEN** вызываются read-методы `Find`, `Abstract` или `Overview`
- **THEN** circuit breaker немедленно возвращает `ErrUnavailable` без ожидания сетевого таймаута до истечения окна cooldown, а после восстановления `Health`/read снова замыкает цепь.

#### Scenario: Fail-closed блокировка URI за пределами viking://resources/ и сквозной RequestID
- **GIVEN** вызов `PutResource`, `Rm`, `Link` или `Unlink` с URI вне `viking://resources/` (либо с path traversal `..` или корнем `viking://resources/` для `Rm`), а также валидный вызов с `WithRequestID(ctx, "req-123")`
- **WHEN** адаптер обрабатывает вызовы
- **THEN** невалидный URI отклоняется до сетевого вызова с `ErrInvalidURI`, а валидный вызов передает `X-Request-ID: req-123` через `WithOptions` без мутации базового клиента.
=======

### Requirement: Автоматическое закрытие открытых ActionPage при завершении задачи
When `PATCH /api/v1/tasks/{id}` transitions a task to status `done` or `archived`, `control-plane` SHALL automatically close all remaining `open` `ActionPage` records associated with that `task_id` (leaving already `answered` or `closed` pages and pages of other tasks untouched), recording `action_page.closed` audit events and `action_page.closed` SSE events honoring audience visibility.

#### Scenario: Перевод задачи в `done` закрывает только ее открытые ActionPage
- **GIVEN** у задачи `T1` есть одна открытая (`open`) и одна отвеченная (`answered`) `ActionPage`, а у задачи `T2` есть одна открытая `ActionPage`
- **WHEN** авторизованный участник переводит `T1` в статус `done` через `PATCH /api/v1/tasks/{T1}`
- **THEN** открытая страница `T1` переводится в статус `closed` с причиной завершения задачи, отвеченная страница `T1` остается `answered`, а открытая страница `T2` остается `open`
>>>>>>> main

### Requirement: Надежное удаление отозванных проекций из OpenViking и актуализация обзоров
When `RevokeMaterial` marks a material as `revoked` in PostgreSQL, `control-plane` SHALL atomically record a deletion intent, SHALL NOT roll back the PostgreSQL revocation if OpenViking is unavailable, and `ReconcileAuthoritativeProjections` SHALL delete the corresponding `viking://resources/` projection via `openviking.Deleter.Rm`, rebuild parent directory `.abstract.md`/`.overview.md` overviews, and prevent `republish_openviking` from re-publishing revoked materials.

#### Scenario: Отзыв материала удаляет проекцию в OpenViking и обновляет обзор каталога
- **GIVEN** активный материал в зоне `confirmed`, опубликованный в `viking://resources/git/repo/doc.md`
- **WHEN** вызывается `RevokeMaterial` и выполняется `ReconcileAuthoritativeProjections`
- **THEN** материал немедленно скрывается в PostgreSQL, `Deleter.Rm` удаляет `viking://resources/git/repo/doc.md`, родительские `.abstract.md`/`.overview.md` пересобираются без этого документа, а повторный `republish_openviking` не восстанавливает его.

#### Scenario: Сходимость удаления после временной недоступности OpenViking
- **GIVEN** OpenViking временно недоступен во время `RevokeMaterial`
- **WHEN** `RevokeMaterial` завершается, а затем OpenViking восстанавливается и запускается `ReconcilePublicationsWorker`
- **THEN** отзыв остается зафиксированным в PostgreSQL, намерение удаления сначала помечается `degraded`, а после восстановления OpenViking ресурс удаляется через `Rm` и намерение переходит в `published`/`deleted`.

### Requirement: Фоновая синхронизация индексации через WaitProcessed и обзоры Confluence
When a background sync worker (`gitsource.Sync`, `confluence.Sync`, or `ReconcilePublicationsWorker`) publishes one or more resources to OpenViking, the worker SHALL publish directory overviews (including for Confluence) and SHALL invoke `openviking.SyncWaiter.WaitProcessed` with a bounded timeout (`<= 30s`) strictly off synchronous HTTP request paths.

#### Scenario: Фоновый батч вызывает WaitProcessed без блокировки HTTP и без отката Postgres
- **GIVEN** фоновая синхронизация Git или Confluence опубликовала обновленные ресурсы, а `SyncWaiter.WaitProcessed` возвращает `ErrorCount > 0`
- **WHEN** воркер завершает пакетную синхронизацию
- **THEN** `PublishDirectoryOverviews` и `WaitProcessed` вызываются один раз в конце батча, ошибка логируется санитизированно без сырого содержимого, а зафиксированные в PostgreSQL материалы сохраняются.

### Requirement: Безопасный стартовый bootstrap акторов без перезаписи рантайм-состояния
При запуске `control-plane` и обработке `BOOTSTRAP_ACTORS` хранилище (`UpsertActor` в `PGStore` и `MemoryStore`) MUST вставлять только отсутствующих акторов (`INSERT INTO actors (...) VALUES (...) ON CONFLICT (id) DO NOTHING`) и MUST NOT перезаписывать `name`, `role`, `active` или `token_hash` уже сохраненных в БД акторов.

#### Scenario: Повторный запуск bootstrap сохраняет смену роли, деактивацию и ротацию токена
- **GIVEN** актор `dev-1` был создан при первом запуске `control-plane` с ролью `member`, `active = true` и токеном `T1`, а затем в рантайме его роль изменили на `admin`, ротировали токен на `T2` (либо деактивировали `active = false`)
- **WHEN** `control-plane` перезапускается и повторно выполняет `UpsertActor` из `BOOTSTRAP_ACTORS` со старыми параметрами `dev-1` (`role = member`, `active = true`, `T1`) и новым актором `dev-2`
- **THEN** новый актор `dev-2` добавляется, а `dev-1` сохраняет рантаймовые `role`, `active` и хеш токена `T2`; старый токен `T1` остается недействительным (`401 Unauthorized`)

### Requirement: Жизненный цикл акторов в хранилище, сериализованная защита последнего активного администратора и транзакционный отзыв сессий
`store.Repository` (`PGStore` и `MemoryStore` с полным паритетом) SHALL предоставлять операции `ListAllActors`, `CreateActor`, `UpdateActorRole`, `SetActorActive` и `RotateActorToken`, генерируя новые токены через `crypto/rand` (не менее 256 бит энтропии) и сохраняя исключительно их `SHA-256` хеш. Понижение роли последнего активного `admin` до `member`/`viewer` или его деактивация MUST отклоняться в режиме fail-closed ошибкой `ErrLastActiveAdmin` (HTTP `409 Conflict`) с сериализацией конкурентных попыток (`pg_advisory_xact_lock` и `FOR UPDATE` в PostgreSQL; эксклюзивная блокировка мьютекса в `MemoryStore`). Деактивация актора (`SetActorActive(..., false)`) и ротация его токена (`RotateActorToken`) MUST атомарно удалять все записи `web_sessions` этого актора в той же транзакции хранилища.

#### Scenario: Понижение или деактивация последнего активного администратора отклоняется с 409 Conflict
- **GIVEN** в системе ровно один активный актор с ролью `admin` (`admin-1`) и активный `member` (`dev-1`)
- **WHEN** администратор пытается изменить роль `admin-1` на `member`/`viewer` или деактивировать `admin-1`
- **THEN** операция завершается ошибкой `ErrLastActiveAdmin` (HTTP `409 Conflict`), роль `admin-1` остается `admin`, `active` остается `true`, а его активные `web_sessions` не удаляются

#### Scenario: Конкурентное понижение или деактивация двух последних администраторов оставляет ровно одного активного администратора
- **GIVEN** в системе ровно два активных администратора (`admin-1` и `admin-2`)
- **WHEN** одновременно выполняются два конкурентных запроса на деактивацию или понижение роли `admin-1` и `admin-2`
- **THEN** сериализация транзакций позволяет завершиться успешно ровно одному запросу, второй запрос получает `ErrLastActiveAdmin` (HTTP `409 Conflict`), и в системе гарантированно остается минимум один активный `admin`

#### Scenario: Деактивация и ротация токена атомарно удаляют web_sessions и отзывают доступ
- **GIVEN** активный актор `dev-1` имеет валидный bearer-токен `T1` и активную браузерную сессию `web_sessions` (`sdd_session`)
- **WHEN** администратор деактивирует `dev-1` либо ротирует токен `dev-1` на `T2`
- **THEN** в той же транзакции удаляются все `web_sessions` актора `dev-1`, последующие запросы со старым токеном `T1` и прежней cookie `sdd_session` получают `401 Unauthorized`, а после ротации новый токен `T2` успешно проходит аутентификацию

### Requirement: Немедленное отключение активных SSE-потоков при деактивации или ротации токена
`control-plane` SHALL вести потокобезопасный реестр активных SSE-подключений `/api/v1/events` по `actor_id` (`DisconnectActor(actorID)`) с повторной проверкой валидности учетных данных сразу после регистрации соединения для исключения race window. При деактивации актора или ротации его токена `control-plane` MUST немедленно разрывать все активные SSE-потоки этого актора.

#### Scenario: Деактивация или ротация токена немедленно закрывает открытый SSE-поток актора
- **GIVEN** актор `dev-1` удерживает активное SSE-соединение `GET /api/v1/events` (`Recovery-Version: recovery.v1`), а другой актор `dev-2` удерживает собственное SSE-соединение
- **WHEN** администратор деактивирует `dev-1` или выполняет ротацию токена `dev-1`
- **THEN** открытый SSE-поток `dev-1` немедленно завершается со стороны сервера, попытка переподключения `dev-1` со старым токеном или cookie получает `401 Unauthorized`, а SSE-поток `dev-2` продолжает работать без прерывания

### Requirement: Административный Huma v2 HTTP API управления акторами и санитизированный аудит
`control-plane` SHALL предоставлять Huma v2 JSON-эндпоинты `GET /api/v1/actors` (поддерживающий `?include_inactive=true` для возврата всех акторов без `token_hash` при сохранении возврата активных акторов по умолчанию), `POST /api/v1/actors`, `PATCH /api/v1/actors/{id}/role`, `POST /api/v1/actors/{id}/deactivate`, `POST /api/v1/actors/{id}/activate` и `POST /api/v1/actors/{id}/rotate-token` с заголовком `Cache-Control: no-store`. Все изменяющие эндпоинты управления акторами MUST требовать роль `admin` и человеческого исполнителя (`human`, отклоняя `member`, `viewer` и агентские запросы с HTTP `403 Forbidden`). Plaintext-токен MUST возвращаться только один раз в теле ответа `POST /api/v1/actors` (`201 Created`) и `POST /api/v1/actors/{id}/rotate-token` (`200 OK`). Записи `audit_events` и логи MUST фиксировать только идентификаторы акторов, действие и исход и MUST NOT содержать plaintext-токены или их `token_hash`.

#### Scenario: Полный CRUD жизненного цикла актора и ротация токена через Admin HTTP API
- **GIVEN** аутентифицированный человек-администратор `admin-1`
- **WHEN** `admin-1` вызывает `POST /api/v1/actors` для создания `qa-1` (`member`), проверяет вход новым токеном `T1`, меняет роль через `PATCH /api/v1/actors/qa-1/role` на `viewer`, ротирует токен через `POST /api/v1/actors/qa-1/rotate-token` на `T2`, деактивирует `qa-1` и затем снова активирует `qa-1`
- **THEN** каждый ответ содержит `Cache-Control: no-store`, `GET /api/v1/actors?include_inactive=true` отражает актуальные статусы без поля `token_hash`, старый токен `T1` после ротации возвращает `401 Unauthorized`, новый `T2` работает после активации, а записи `audit_events` содержат `actor_id`, действие и исход без каких-либо значений `T1`, `T2` или их хешей

#### Scenario: Не-администратор и агент получают 403 Forbidden на изменяющих эндпоинтах акторов
- **GIVEN** аутентифицированные акторы `dev-1` (`member`), `viewer-1` (`viewer`) и агентский запрос с токеном `admin-1` и заголовком `X-Executor-Kind: agent` (или `X-Agent-Kind: codex`)
- **WHEN** любой из них вызывает `POST /api/v1/actors`, `PATCH /api/v1/actors/{id}/role`, `POST /api/v1/actors/{id}/deactivate`, `POST /api/v1/actors/{id}/activate` или `POST /api/v1/actors/{id}/rotate-token`
- **THEN** `control-plane` возвращает HTTP `403 Forbidden` и не изменяет состояние акторов или их сессий

### Requirement: Чисто Go SSR-страница `/team` с одноразовым показом токена и защитой от кэширования
`control-plane` SHALL предоставлять серверную HTML-страницу `GET /team` и ссылку на нее в верхней навигации (`topNavShell`), отображающую список всех участников команды (активных и деактивированных с соответствующим бейджем, ролью и ID) всем аутентифицированным пользователям и возвращающую форму входа неаутентифицированным до обращения к таблице `actors`. Административные формы (`POST /team/actors`, `POST /team/actors/{id}/role`, `POST /team/actors/{id}/deactivate`, `POST /team/actors/{id}/activate`, `POST /team/actors/{id}/rotate-token`) MUST быть доступны только `admin` с браузерной cookie-сессией и валидным `csrf_token`. Все ответы `/team` MUST отправляться с `Content-Security-Policy` (`actionPageCSP`) и `Cache-Control: no-store`. Одноразовый баннер с plaintext-токеном при создании или ротации MUST рендериться исключительно в немедленном POST-ответе с атрибутом `hx-history="false"` и MUST NOT быть доступен при последующем `GET /team`.

#### Scenario: Администратор управляет участниками на `/team` и видит новый токен ровно один раз
- **GIVEN** администратор вошел через браузерную cookie-сессию `sdd_session` с валидным `csrf_token`
- **WHEN** администратор открывает `GET /team`, отправляет форму `POST /team/actors` (либо `POST /team/actors/{id}/rotate-token`) с валидным `csrf_token`, а затем перезагружает `GET /team`
- **THEN** `GET /team` и POST-ответ возвращаются с `Content-Security-Policy: actionPageCSP` и `Cache-Control: no-store`, немедленный POST-ответ содержит одноразовый баннер с plaintext-токеном и атрибутом `hx-history="false"`, а последующий `GET /team` показывает участника в списке без plaintext-токена и без `token_hash`

#### Scenario: Обычный участник видит справочник `/team` только для чтения, а POST без CSRF или прав admin блокируется
- **GIVEN** аутентифицированный `member` или `viewer` в браузерной сессии, а также `admin` с отсутствующим или неверным `csrf_token`
- **WHEN** `member`/`viewer` открывает `GET /team` и пытается отправить `POST /team/actors`, либо `admin` отправляет `POST /team/actors/dev-1/deactivate` с неверным `csrf_token`
- **THEN** `GET /team` показывает справочник команды (включая деактивированных участников) без административных форм, а все неавторизованные или не прошедшие CSRF-проверку POST-запросы возвращают HTTP `403 Forbidden` без изменения состояния

### Requirement: Редакционная таблица участников и компактное меню управления на `/team`
The `/team` SSR page SHALL render team members in a dedicated aligned table layout (`.tg-team-table` with header row and per-member rows showing monogram avatar, display name, click-to-copy actor ID, localized role badge, active/deactivated status, and concise date) rather than flat multi-button rows. Administrative per-actor actions (role update, token rotation, activate/deactivate) SHALL be grouped inside a compact per-row disclosure menu (`.tg-team-menu`), the create-actor form SHALL reside in a collapsible top toolbar disclosure (`.tg-team-add`, auto-opened on validation error), and the deactivate control for the sole active administrator SHALL be visibly disabled in the UI while retaining server-side `409` enforcement and all existing CSRF, `actionPageCSP`, `Cache-Control: no-store`, and `hx-history="false"` invariants.

#### Scenario: Чистая редакционная таблица `/team` с компактным меню действий и свернутой формой добавления
- **GIVEN** аутентифицированный администратор открывает `GET /team` в репозитории с одним активным `admin`, одним `member` и одним деактивированным участником
- **WHEN** сервер рендерит HTML-страницу `/team`
- **THEN** ответ содержит выровненную таблицу `.tg-team-table` с аватарами-монограммами, локализованными ролями (`Админ`, `Участник`), статусом `Деактивирован`, компактным меню `.tg-team-menu` для строк и свернутым блоком `.tg-team-add` для создания участника, при этом кнопка деактивации для единственного активного администратора отключена (`disabled`), а заголовки `Content-Security-Policy: actionPageCSP` и `Cache-Control: no-store` сохранены

### Requirement: Наблюдаемость OpenViking через официальный Go SDK
When `control-plane` запрашивает диагностическое состояние OpenViking, `internal/openviking` SHALL предоставлять опциональный интерфейс `Observer` поверх официального Go SDK (`GetStatus`, `QueueStatus`, `ModelsStatus`, `VikingDBStatus`, `ListTasks`) с санитизацией ошибок и защитой circuit breaker, а `control-plane` SHALL предоставлять аутентифицированный read-only эндпоинт `GET /api/v1/openviking/status` без изменения публичного контракта `GET /health`.

#### Scenario: Аутентифицированный участник получает диагностику наблюдателя OpenViking
- **GIVEN** `control-plane` подключен к OpenViking, который отвечает на `GetStatus` и `ListTasks` с состоянием моделей, VikingDB и очереди индексации
- **WHEN** аутентифицированный актор (`admin`, `member` или `viewer`) вызывает `GET /api/v1/openviking/status?include_tasks=true&task_limit=5`
- **THEN** `control-plane` возвращает HTTP `200 OK` с полями `configured=true`, `observer_supported=true`, `healthy`, `models_ok`, `vikingdb_ok`, `queue_pending`, `queue_errors` и не более 5 санитизированных задач без утечки API-ключей или сырых промптов

#### Scenario: Деградация моделей или недоступность OpenViking отражается без 500-ошибки
- **GIVEN** OpenViking возвращает `models_ok=false` либо временно недоступен по сети
- **WHEN** вызывается `GET /api/v1/openviking/status` или выполняется `ctx doctor`
- **THEN** `GET /api/v1/openviking/status` возвращает HTTP `200 OK` с `healthy=false` и санитизированным `degraded_reason`, а `ctx doctor` фиксирует проверку `openviking_observer` со статусом `WARN` и подсказкой по диагностике

### Requirement: Проверка консистентности и операторская переиндексация OpenViking
When оператор или агент проверяет целостность индекса, `internal/openviking` SHALL предоставлять опциональный интерфейс `ConsistencyManager` (`CheckConsistency`, `Reindex`) строго для URI под `viking://resources` (включая корень `viking://resources`), а `control-plane` SHALL предоставлять read-only `GET /api/v1/openviking/consistency` для аутентифицированных акторов и admin-only `POST /api/v1/openviking/reindex` с записью санитизированного события в `audit_events`.

#### Scenario: Проверка консистентности поддерева и блокировка недопустимого URI
- **GIVEN** аутентифицированный актор обращается к `GET /api/v1/openviking/consistency`
- **WHEN** передан валидный `uri=viking://resources/specs`, а затем недопустимый `uri=viking://agent/../etc`
- **THEN** для валидного URI возвращается HTTP `200 OK` с отчетом `consistent` и `issue_count`, а для недопустимого URI возвращается HTTP `400 Bad Request` без обращения к OpenViking

#### Scenario: Переиндексация доступна только admin и фиксируется в аудите
- **GIVEN** в `control-plane` зарегистрированы активные акторы с ролями `member` и `admin`
- **WHEN** `member` вызывает `POST /api/v1/openviking/reindex`, а затем `admin` вызывает `POST /api/v1/openviking/reindex` для `uri=viking://resources/specs`
- **THEN** запрос `member` отклоняется с HTTP `403 Forbidden`, а запрос `admin` вызывает `Reindex` с системной идентичностью (`WithSystemPublisher`), возвращает HTTP `200 OK` с `uri`/`task_id`/`status` и записывает событие `openviking.reindex` (`audience=team`) в `audit_events`

### Requirement: Разделение CLI-диагностики агента и операторской переиндексации
When диагностика OpenViking запускается из CLI, `ctx agent ov` SHALL предоставлять только read-only подкоманды (`status`, `consistency`), тогда как мутирующая команда `reindex` MUST быть доступна только в операторском пространстве `ctx ov reindex`.

#### Scenario: Агент выполняет read-only диагностику без доступа к reindex
- **GIVEN** настроенный `control-plane` с доступными эндпоинтами `/api/v1/openviking/*`
- **WHEN** вызываются `ctx agent ov status --json` и `ctx agent ov consistency --json`
- **THEN** обе команды возвращают структурированный JSON от `control-plane`, а подкоманда `ctx agent ov reindex` отсутствует в CLI-контракте `AgentCmd`

### Requirement: Пакетная синхронизация источников и перепубликация в OpenViking с fail-closed сканированием
When `control-plane` синхронизирует Git/Confluence источники или выполняет `RepublishOpenViking`, система SHALL просканировать все материалы на секреты (fail-closed) и замаскировать PII ДО публикации, а затем использовать `BatchPublisher.BatchPutResources` при его наличии (с fallback на `PutResource`) и корректно обновлять статус `PublicationIntent` (`Confirmed`/`Degraded`).

#### Scenario: Git-синхронизация и `RepublishOpenViking` публикуют очищенные документы батчем
- **GIVEN** `control-plane` с `Publisher`, реализующим `BatchPublisher`, и набором очищенных документов (без секретов)
- **WHEN** выполняется синхронизация Git-источника или `POST /api/v1/sources/sync` с `republish_openviking=true`
- **THEN** документы отправляются через `BatchPutResources`, намерения публикации переводятся в `Confirmed`, а при наличии секрета хотя бы в одном материале публикация блокируется fail-closed с нулем вызовов OpenViking

### Requirement: Проброс `TargetURIs` и `ScoreThreshold` в OpenViking при сборке пакета и гибридном поиске
When `contextpack.Assemble` или `contextpack.HybridSearch` выполняет семантический поиск с `Publisher`, реализующим `openviking.ScopedSearcher`, система SHALL передавать `TargetURIs`/`TargetURI` и `ScoreThreshold` напрямую в `FindScoped` (с fallback на `Searcher.Find`), сохраняя пост-фильтрацию по авторитетному состоянию PostgreSQL (исключение `revoked` и внеобластных материалов).

#### Scenario: `Assemble` и `HybridSearch` используют `ScopedSearcher` и сохраняют fail-closed фильтрацию
- **GIVEN** `control-plane` с `ScopedSearcher` и активными/отозванными материалами в PostgreSQL
- **WHEN** вызываются `Assemble` с `TargetURIs: ["viking://resources/specs"]` и `ScoreThreshold: 0.45` или `HybridSearch` с `TargetURI: "viking://resources/specs"`
- **THEN** в `FindScoped` передаются заданные `TargetURIs` и `ScoreThreshold`, а отозванные материалы исключаются из результата даже если их вернул семантический поиск

### Requirement: Прозрачная обработка ошибок публикации предложения в OpenViking и zero-PII логирование
При сбое `deps.OV.PutResource` в `approveProposalCore` (`POST /api/v1/proposals/{id}/approve`) `control-plane` SHALL записывать структурированный лог `slog.WarnContext` с `proposal_id`, `viking_uri` и санитизированной ошибкой `err` (без сырого заголовка, тела предложения, PII, токенов или секретов). Если ошибка оборачивает `openviking.ErrPathBusy` или `openviking.ErrUnavailable`, `control-plane` SHALL возвращать `HTTP 503 Service Unavailable` с понятным retryable-сообщением; для прочих ошибок публикации `control-plane` SHALL возвращать `HTTP 502 Bad Gateway`. В обоих случаях активный материал в PostgreSQL MUST NOT создаваться до успешной публикации, а предложение SHALL оставаться в восстанавливаемом состоянии `ProposalPublishing` для идемпотентного повторного утверждения по тому же `expected_sha256`.

#### Scenario: Временная занятость или недоступность OpenViking возвращает 503 Service Unavailable с zero-PII логом
- **GIVEN** существует ожидающее предложение `P1` с `blob_sha256 = H1`, содержащее чувствительный текст в теле, а `deps.OV.PutResource` возвращает ошибку, оборачивающую `openviking.ErrPathBusy` или `openviking.ErrUnavailable`
- **WHEN** `admin` вызывает `POST /api/v1/proposals/P1/approve` с `expected_sha256 = H1`
- **THEN** `control-plane` возвращает `HTTP 503 Service Unavailable` с retryable-сообщением, пишет `slog.WarnContext` с `proposal_id = P1`, `viking_uri` и санитизированной ошибкой без текста предложения или PII, и не создает активный материал в PostgreSQL

#### Scenario: Прочие ошибки OpenViking возвращают 502 Bad Gateway с zero-PII логом
- **GIVEN** существует ожидающее предложение `P1` с `blob_sha256 = H1`, а `deps.OV.PutResource` возвращает не-retryable ошибку (не `ErrPathBusy` и не `ErrUnavailable`)
- **WHEN** `admin` вызывает `POST /api/v1/proposals/P1/approve` с `expected_sha256 = H1`
- **THEN** `control-plane` возвращает `HTTP 502 Bad Gateway` с сообщением `publish to openviking failed`, пишет `slog.WarnContext` с `proposal_id = P1`, `viking_uri` и санитизированной ошибкой без текста предложения или PII, и не создает активный материал в PostgreSQL

#### Scenario: Повторное утверждение после временной ошибки 503 идемпотентно завершает публикацию
- **GIVEN** первая попытка `POST /api/v1/proposals/P1/approve` с `expected_sha256 = H1` завершилась `HTTP 503` из-за `ErrPathBusy`, оставив предложение в статусе `ProposalPublishing`
- **WHEN** OpenViking освобождает блокировку и `admin` повторно вызывает `POST /api/v1/proposals/P1/approve` с тем же `expected_sha256 = H1`
- **THEN** `control-plane` успешно публикует ресурс в OpenViking, фиксирует активный материал в PostgreSQL и переводит предложение `P1` в статус `approved` с ответом `HTTP 200 OK`

### Requirement: Потоковый экспорт журнала аудита в CSV
Система SHALL предоставлять HTTP-эндпоинт `GET /api/v1/audit/export.csv`, который потоково выгружает записи `audit_events` в формате RFC 4180 CSV (`Content-Type: text/csv; charset=utf-8`, `Content-Disposition: attachment; filename="audit-export.csv"`, `Cache-Control: no-store`) с использованием курсорной батчевой выборки по `(occurred_at DESC, id DESC)` и поддержкой опциональных query-фильтров `session_id`, `decision`, `from` (RFC3339) и `to` (RFC3339).

#### Scenario: Потоковая выгрузка нескольких батчей администратором
- GIVEN в `audit_events` сохранено более одного батча записей аудита (например, >500 записей)
- WHEN аутентифицированный пользователь с ролью `admin` выполняет `GET /api/v1/audit/export.csv`
- THEN сервер возвращает `200 OK` с заголовками `Content-Type: text/csv; charset=utf-8` и `Content-Disposition: attachment; filename="audit-export.csv"`
- AND тело ответа содержит строку заголовков CSV и все соответствующие записи в порядке `occurred_at DESC, id DESC` без усечения до одного батча

#### Scenario: Фильтрация экспорта по параметрам запроса
- GIVEN в `audit_events` есть записи с разными `session_id`, `decision` и `occurred_at`
- WHEN пользователь с ролью `admin` выполняет `GET /api/v1/audit/export.csv?session_id=<sid>&decision=deny&from=<rfc3339>&to=<rfc3339>`
- THEN в CSV попадают только записи, удовлетворяющие всем переданным фильтрам

### Requirement: RBAC только для роли admin на экспорт аудита
Эндпоинт `GET /api/v1/audit/export.csv` MUST быть доступен исключительно аутентифицированным пользователям с ролью `admin`; проверка аутентификации и роли MUST выполняться до отправки статуса `200 OK` и тела CSV.

#### Scenario: Неаутентифицированный запрос отклоняется с 401
- GIVEN клиент не передает валидный токен или сессию
- WHEN клиент выполняет `GET /api/v1/audit/export.csv`
- THEN сервер возвращает `401 Unauthorized` и не отправляет CSV-данные

#### Scenario: Пользователь без роли admin отклоняется с 403
- GIVEN аутентифицированный пользователь имеет роль отличную от `admin` (например, `developer` или `reviewer`)
- WHEN пользователь выполняет `GET /api/v1/audit/export.csv`
- THEN сервер возвращает `403 Forbidden` и не отправляет CSV-данные

### Requirement: Обязательное редактирование PII в экспортируемом CSV
Перед записью каждой строки CSV система MUST применять `security.RedactPII` ко всем текстовым полям записи `audit_events`, чтобы в выгрузке отсутствовали сырые email, телефоны, номера карт, счетов, СНИЛС, паспортные данные, ИНН и ОГРН.

#### Scenario: Маскирование PII в полях записи аудита
- GIVEN запись `audit_events` содержит email-адрес и номер телефона РФ в полях `reason` и `file_path`
- WHEN администратор выполняет `GET /api/v1/audit/export.csv`
- THEN соответствующие ячейки CSV содержат `[REDACTED:EMAIL]` и `[REDACTED:PHONE]` и не содержат исходных PII

### Requirement: Защита ячеек CSV от formula injection
После редактирования PII система MUST нейтрализовать потенциальные формулы в каждой текстовой ячейке CSV: если значение начинается с опасного префикса (`=`, `+`, `-`, `@`, `\t`, `\r`, в том числе после ведущих пробелов), система MUST предварять значение одинарной кавычкой `'`.

#### Scenario: Экранирование опасных префиксов формул в ячейках CSV
- GIVEN записи `audit_events` содержат в `reason` значения `=CMD|' /C calc'!A0`, `+1+1`, `-2+3`, `@SUM(1+1)` и `  =HYPERLINK("http://evil")`
- WHEN администратор выполняет `GET /api/v1/audit/export.csv`
- THEN каждая опасная ячейка в CSV начинается с префикса `'` (например, `'=CMD|' /C calc'!A0`)
- AND обычные значения без опасных префиксов остаются без лишнего префикса `'`

### Requirement: Устойчивая верстка и двухстрочное отображение длинных элементов палитры Ctrl+K
Палитра команд `Ctrl+K` (`<dialog id="tg-cmdk">`) SHALL отображать заголовок элемента в однострочной области `.tg-cmdk-title` с обрезкой по многоточию (`text-overflow: ellipsis`), выносить длинные описания (включая описание следующего открытого запроса во входящих) во вторую строку `.tg-cmdk-subtitle` и ограничивать правую колонку `.tg-cmdk-meta` по ширине с `text-overflow: ellipsis`, исключая сдавливание заголовка и выход текста за правую границу диалога.

#### Scenario: Длинное описание команды не ломает верстку строки
- GIVEN в палитре `Ctrl+K` присутствует команда «Следующий открытый запрос во входящих» с длинным описанием запроса
- WHEN пользователь открывает палитру `Ctrl+K`
- THEN заголовок команды отображается в `.tg-cmdk-title` без многострочного сдавливания
- AND описание запроса отображается в `.tg-cmdk-subtitle` с обрезкой `ellipsis`, не выходя за правую границу диалога

### Requirement: Подсветка совпадений, клавиатурная навигация и релевантный подвал палитры Ctrl+K
Палитра `Ctrl+K` SHALL безопасно подсвечивать совпадения поискового запроса в заголовках через DOM-узлы `<mark class="tg-cmdk-mark">` без `innerHTML`, поддерживать навигацию клавишами `ArrowDown`/`ArrowUp` и `Ctrl+N`/`Ctrl+P`, синхронизировать активную строку при наведении мыши, сбрасывать прокрутку списка при открытии и отображать в `.tg-cmdk-foot` подсказки горячих клавиш, релевантные работе внутри палитры.

#### Scenario: Поиск и навигация в палитре Ctrl+K
- GIVEN пользователь открыл палитру `Ctrl+K` и ввел поисковый запрос
- WHEN отображаются совпавшие элементы списка
- THEN совпавший фрагмент текста выделяется элементом `<mark class="tg-cmdk-mark">`
- AND активная строка визуально выделена классом `.is-active` и обновляется по `ArrowDown`/`ArrowUp`, `Ctrl+N`/`Ctrl+P` и наведению мыши

### Requirement: Кросс-платформенная сборка и публикация GitHub Releases (macOS, Linux, Windows)
Сборка релиза (`make release`) и workflow `.github/workflows/release.yml` SHALL собирать бинарники `ctx` для `darwin/arm64`, `darwin/amd64`, `linux/amd64`, `linux/arm64`, `windows/amd64` (`.exe`), `windows/arm64` (`.exe`), генерировать `checksums.txt` с SHA-256 и публиковать бинарники, `checksums.txt`, `install.sh` и `install.ps1` в GitHub Releases после прохождения `go vet` и `go test`.

#### Scenario: Релизный workflow включает проверки и Windows-артефакты
- GIVEN репозиторий содержит `Makefile` и `.github/workflows/release.yml`
- WHEN запускается публикация релиза по тегу `v*` или `workflow_dispatch`
- THEN сначала выполняются `go vet ./...` и `go test ./...`
- AND в ассеты релиза попадают `ctx-windows-amd64.exe`, `ctx-windows-arm64.exe`, бинарники macOS/Linux, `checksums.txt`, `install.sh` и `install.ps1`

### Requirement: Автономные установщики с fail-closed проверкой SHA-256
Установщики `scripts/install.sh` (macOS/Linux) и `scripts/install.ps1` (Windows) MUST загружать целевой бинарник и `checksums.txt` из GitHub Releases (или `CTX_BASE_URL`), проверять совпадение SHA-256 в режиме fail-closed и устанавливать бинарник только при успешной проверке.

#### Scenario: Успешная установка через scripts/install.sh с проверкой SHA-256
- GIVEN `CTX_BASE_URL` отдает бинарник `ctx-<os>-<arch>` и корректный `checksums.txt`
- WHEN выполняется `scripts/install.sh` с `CTX_INSTALL_DIR` во временном каталоге
- THEN скрипт завершается с кодом `0` и устанавливает исполняемый файл `ctx` в `CTX_INSTALL_DIR`

#### Scenario: Fail-closed отказ при несовпадении SHA-256
- GIVEN `CTX_BASE_URL` отдает бинарник `ctx-<os>-<arch>` и `checksums.txt` с неверной контрольной суммой
- WHEN выполняется `scripts/install.sh`
- THEN скрипт завершается с ненулевым кодом и не устанавливает бинарник в `CTX_INSTALL_DIR`

### Requirement: Публикация страницы установки и скриптов на GitHub Pages
Workflow `.github/workflows/pages.yml` SHALL публиковать на GitHub Pages статическую страницу `docs/site/index.html` вместе с копиями `scripts/install.sh` (`/install.sh`) и `scripts/install.ps1` (`/install.ps1`) при обновлении ветки `main`, публикации тега `v*` или ручном запуске `workflow_dispatch`.

#### Scenario: Сборка артефакта GitHub Pages включает index.html, install.sh и install.ps1
- GIVEN в репозитории присутствуют `.github/workflows/pages.yml`, `docs/site/index.html`, `scripts/install.sh` и `scripts/install.ps1`
- WHEN запускается workflow `pages.yml`
- THEN в артефакт GitHub Pages включаются `index.html`, `install.sh`, `install.ps1` и `.nojekyll` и выполняется деплой через `actions/deploy-pages`

### Requirement: Кросс-компиляция cmd/ctx и cmd/ctx-serve под Windows и герметичный Release CI
Пакет `internal/harness` SHALL компилироваться под `GOOS=windows` (`amd64`, `arm64`) с сохранением `O_NOFOLLOW|O_NONBLOCK` и `renameio.WriteFile` на Unix-платформах, а шаг `Verify` в `.github/workflows/release.yml` SHALL задавать `GIT_AUTHOR_NAME`, `GIT_AUTHOR_EMAIL`, `GIT_COMMITTER_NAME` и `GIT_COMMITTER_EMAIL` для прохождения git-тестов на чистом GitHub Actions runner.

#### Scenario: Успешная кросс-компиляция cmd/ctx под windows/amd64 и windows/arm64
- GIVEN `internal/harness` разделяет платформо-зависимые вызовы `openEvidenceFile` и `atomicWriteFile` по build-тегам `unix` и `windows`
- WHEN выполняется `CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./cmd/ctx` и `GOARCH=arm64`
- THEN обе сборки завершаются с кодом `0` без ошибок компиляции

### Requirement: Health-gated стартовая публикация встроенных навыков OpenViking
При запуске `ctx-serve` фоновая публикация встроенных навыков в OpenViking MUST проверять готовность OpenViking через `Health(ctx)` до вызова `PutSkill`, чтобы стартовая недоступность OpenViking не вызывала серию таймаутов и не открывала глобальный circuit breaker для последующих запросов утверждения предложений.

#### Scenario: Публикация навыков ждет готовности Health без вызова PutSkill
- GIVEN OpenViking возвращает ошибку на первые 2 вызова `Health(ctx)` и `nil` на 3-й вызов
- WHEN запускается `publishBuiltinOpenVikingSkillsWithRetry`
- THEN `publishFn` (`PutSkill`) не вызывается во время первых двух неудачных проверок `Health`
- AND после успешного `Health` `publishFn` вызывается ровно 1 раз и завершается без ошибки

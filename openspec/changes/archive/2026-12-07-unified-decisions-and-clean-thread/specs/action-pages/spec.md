# Capability: action-pages

## MODIFIED Requirements

### Requirement: Транзакционная фиксация ответа на странице действия, записи в тред и события SSE
When a human submits a valid response to `POST /p/{id}/respond`, `control-plane` SHALL atomically commit inside a single PostgreSQL transaction the `action_pages` state transition to `answered` and the metadata-only `action_page.responded` event in `events` without duplicating the response as a synthetic `reply` row in `task_messages` and without leaking raw comment text into SSE, logs, or audit.

#### Scenario: Единая транзакция ответа и события SSE без эхо-дубля в task_messages
- **GIVEN** открытая страница действия `/p/{id}`, привязанная к задаче `task_id` и адресату `recipient_actor_id`
- **WHEN** адресат отправляет валидный ответ через `POST /p/{id}/respond` с cookie `sdd_session`, CSRF-токеном и точным `page_sha256`
- **THEN** ответ на `/p/{id}` и метаданные события `action_page.responded` фиксируются атомарно в одной транзакции, в `task_messages` НЕ создается дублирующая запись ответа, а `/t/{task_id}` отображает карточку страницы и ее ответ напрямую из `action_pages`.

## ADDED Requirements

### Requirement: Единый Decision Request для согласования proposals и specs через Go SSR `/p/{id}` и `/proposals`
`control-plane` SHALL support `kind` (`checkpoint`, `question`, `proposal_approve`, `spec_approve`, `signoff`), `target_id`, `target_sha256`, and `target_revision` on `action_pages` with open-page deduplication by `(kind, target_id)`, SHALL render pure-Go SSR `/proposals` and decision-page creation endpoints for pending proposals and draft specs, and SHALL enforce `RoleAdmin`, exact SHA/revision verification, and fail-closed OpenViking publication BEFORE marking `proposal_approve` or `spec_approve` pages as `answered`.

#### Scenario: Администратор утверждает team proposal через единую страницу /p/{id}
- **GIVEN** pending proposal в `control-plane` и открытая Decision Page `/p/{id}` с `kind=proposal_approve`, `target_id=<proposal_id>` и `target_sha256=<blob_sha256>`
- **WHEN** `member` пытается отправить `approve` на `POST /p/{id}/respond`, а затем `admin` отправляет `approve` с cookie `sdd_session`, CSRF и точным `page_sha256`
- **THEN** запрос `member` отклоняется с `403 Forbidden`, запрос `admin` публикует материал в OpenViking и `CommitSourceVersion`, переводит proposal в `approved` и страницу в `answered`; при ошибке OpenViking возвращается `502` и страница остается `open`.

#### Scenario: Администратор утверждает draft spec через /p/{id} и /proposals рендерится на embed.FS
- **GIVEN** draft spec с известными `current_sha256` и `revision`, и `control-plane`, запущенный без Web SPA
- **WHEN** администратор открывает `/proposals` и создает/подтверждает Decision Page `kind=spec_approve` с точным `target_sha256` и `target_revision`
- **THEN** HTML рендерится из встроенных `embed.FS` шаблонов со строгим заголовком `Content-Security-Policy`, а спецификация переходит в `approved` при фиксации ответа.

### Requirement: SQL-уровень фильтрации ACL и пакетная загрузка workflows в `/inbox` и списках
`control-plane` SHALL enforce audience ACL (`team` vs `restricted`) inside the store query layer (`ListActionPages` and `ListTaskMessages`) BEFORE applying `LIMIT`, and SHALL batch-load `task_workflows` via `ListWorkflows` without N+1 queries in `/inbox`, `/api/v1/pages`, `/api/v1/tasks/{id}/messages`, and `/tasks`.

#### Scenario: Обилие чужих restricted-страниц не вытесняет видимые элементы во входящих
- **GIVEN** в хранилище создано более 200 открытых `restricted` страниц действия, недоступных `dev-1`, и 1 более старая страница, адресованная `dev-1`
- **WHEN** `dev-1` запрашивает `GET /api/v1/inbox?scope=mine` или `GET /api/v1/pages`
- **THEN** фильтр ACL выполняется до `LIMIT` и страница, адресованная `dev-1`, присутствует в выдаче.

### Requirement: Рабочий экран входящих
При открытии почты система SHALL показывать один пункт почты в основной навигации, заголовок "Входящие" и вкладки "Для меня", "Жду ответа", "Вся почта". Строка SHALL начинаться с темы, различать личное и командное обращение, согласование и комментарий, сохранять видимость и предупреждение о версии. На узком экране метаданные SHALL переноситься под тему.

#### Scenario: Вкладка ведет к сообщению, объясняющему попадание треда в выборку
- **GIVEN** старый видимый личный вопрос без ответа и более поздняя посторонняя реплика в том же треде
- **WHEN** адресат открывает "Для меня", автор открывает "Жду ответа", а затем каждый открывает "Вся почта"
- **THEN** первые две строки показывают фрагмент вопроса и ведут к его якорю; в полной почте якорь соответствует последней видимой активности. Для нескольких подходящих сообщений выбирается самое свежее видимое.

#### Scenario: Участник различает адресацию и контекст пустой выборки
- **GIVEN** личное обращение, вопрос команде, согласование и адресованный комментарий
- **WHEN** участник просматривает строки, затем переключает вкладку при активном фильтре задачи с пустой выдачей
- **THEN** строки различают причину появления; фильтр сохраняется, пустое состояние называет выбранную задачу и предлагает снять фильтр. Без фильтра текст соответствует выбранной вкладке и не заявляет об отсутствии всей переписки.

### Requirement: Канонический короткий адрес согласования задачи
При формировании ссылки на согласование задачи система SHALL использовать /r/{id} и сохранять параметр snapshot. Ранее выданные /review/{id} SHALL открывать то же решение с теми же проверками доступа, снимка и подписи.

#### Scenario: Старое приглашение и новая ссылка открывают один снимок
- **GIVEN** ожидающее согласование и ранее выданный URL /review/{id}?snapshot=...
- **WHEN** участник открывает этот URL или новую ссылку /r/{id}?snapshot=... из почты
- **THEN** оба пути применяют одинаковую проверку снимка и поддерживают штатное подписание; устаревший снимок не позволяет подтвердить новое решение.

### Requirement: Поиск в почте
При открытии /inbox с параметром q система SHALL искать буквальную подстроку без учета регистра в теме, ключе и названии задачи и тексте видимых реплик. Поиск SHALL учитывать scope, task_id и ACL до ограничения числа результатов. Пустая после удаления крайних пробелов строка SHALL показывать обычную вкладку. Переключение вкладок SHALL сохранять q и task_id; очистка q SHALL сохранять вкладку и задачу.

#### Scenario: Поиск по старой реплике
- **GIVEN** доступный тред выбранной вкладки содержит старую реплику с искомым словом за пределами первой страницы и более позднее сообщение без этого слова
- **WHEN** участник ищет слово в другом регистре
- **THEN** строка показывает фрагмент найденной реплики и ведет к ее якорю; при нескольких совпадениях выбирается самая свежая видимая совпавшая реплика.

#### Scenario: Ограничение поиска и выход из пустого результата
- **GIVEN** выбран фильтр задачи и искомая строка есть только в чужой restricted-реплике или в другой задаче
- **WHEN** участник отправляет поиск, а затем очищает строку
- **THEN** появляется "Ничего не найдено" с действием "Очистить поиск", скрытые совпадения не раскрываются; после очистки восстанавливается та же вкладка с тем же фильтром задачи.

### Requirement: Название спецификации при чтении
При рендеринге /s/{slug} система SHALL показывать название один раз, если первый содержательный блок Markdown является H1 с тем же видимым текстом. Исходная спецификация SHALL сохраняться без изменений.

#### Scenario: Документ начинается с собственного названия
- **GIVEN** название документа "Capability: action-pages" и совпадающий начальный H1
- **WHEN** пользователь открывает страницу спецификации
- **THEN** название показывается один раз; раздел Requirements и последующее содержание сохраняются. При отличающемся или отсутствующем начальном H1 содержание отображается полностью.

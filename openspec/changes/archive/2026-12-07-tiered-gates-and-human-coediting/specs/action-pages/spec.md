## ADDED Requirements

### Requirement: Уровни гейтов L0-L3, приоритизация /inbox и быстрый ответ L1
Система MUST поддерживать классификацию обращений по уровням гейтов (`L0` для `task_messages.kind=status_note`, `L1|L2|L3` для `action_pages.gate_level` со значением по умолчанию `L2`), приоритизировать открытые элементы в `/inbox` и `/api/v1/inbox` в порядке `L3 -> L2 -> L1 -> L0/прочее` (с сортировкой по `updated_at DESC` при равном уровне), поддерживать фильтрацию `?gate=L3|L2|L1|L0`, отображать русские бейджи уровней, обеспечивать быстрый 1-клик ответ для открытых `L1` страниц (`mode=single`) прямо из `/inbox` и требовать явного подтверждения для `L3` на `/p/{id}`.

#### Scenario: Приоритизация открытых элементов /inbox и фильтр по уровню гейта
- GIVEN в control-plane созданы открытые ActionPage уровней `L1`, `L2` и `L3` (причем `L1` создана позже `L3`) и сообщение `status_note` (`L0`)
- WHEN пользователь открывает `GET /inbox` или вызывает `GET /api/v1/inbox`
- THEN открытые элементы упорядочены строго `L3 -> L2 -> L1`, в HTML отображаются бейджи `L3 · Эскалация`, `L2 · Чекпоинт`, `L1 · Уточнение`, `status_note` не засоряет `scope=mine`, а фильтр `?gate=L3` возвращает только элементы уровня `L3`

#### Scenario: Быстрый 1-клик ответ L1 из /inbox и обязательное подтверждение L3
- GIVEN открыты ActionPage уровня `L1` (`mode=single`) и ActionPage уровня `L3`
- WHEN авторизованный участник в `/inbox` нажимает 1-клик кнопку варианта на `L1` странице (с валидным `_csrf`, `page_sha256` и `return_to=/inbox`)
- THEN `POST /p/{id}/respond` фиксирует ответ, перенаправляет на `/inbox` (`303 See Other`), а попытка ответить на `L3` страницу без явного подтверждения `confirm_l3` отклоняется с `422 Unprocessable Entity` (и фиксируется только при явном `confirm_l3=true`)

### Requirement: Структурированные замечания ревью annotations[] на /p/{id}, /r/{id} и /t/{id}
Система MUST принимать структурированные замечания `annotations[]` (`file_path`, `line_range`, `requirement_ref`, `comment`) при ответе на `/p/{id}` (JSON и HTML) и при фиксации решения на `/r/{id}` (`/api/v1/tasks/{id}/workflow/decision` и `/workflow/decision/confirm`), проверять их fail-closed сканером секретов/PII и санитизировать `file_path` (запрещая абсолютные пути хоста, `..` и `\`), а также отображать сохраненные замечания в `GET /api/v1/pages/{id}`, `/p/{id}`, `/r/{id}` и `/t/{id}`.

#### Scenario: Сохранение и отображение структурированных замечаний с защитой от утечек
- GIVEN открыта ActionPage `/p/{id}` и пользователь отправляет ответ с `annotations[]` (`file_path: "internal/api/action_pages.go"`, `line_range: "520-540"`, `requirement_ref: "R3"`, `comment: "Уточнить проверку L3"`)
- WHEN вызывается `POST /p/{id}/respond`
- THEN замечания сохраняются в `ActionPageResponse.Annotations`, возвращаются в `GET /api/v1/pages/{id}`, отображаются в HTML на `/p/{id}` и `/t/{id}`, а SSE `action_page.responded` содержит только метаданные (`gate_level`, `annotations_count`) без сырого текста

#### Scenario: Блокировка секретов и небезопасных путей в annotations[]
- GIVEN пользователь или клиент передает в `annotations[]` путь `file_path: "/Users/secret/.env"` или `../escape.go`, либо секретный токен в `comment`
- WHEN вызывается `POST /p/{id}/respond` или `POST /api/v1/tasks/{id}/workflow/decision/confirm`
- THEN запрос отклоняется fail-closed со статусом `422 Unprocessable Entity`, и данные не записываются в хранилище

# Capability: task-context-assembly

## ADDED Requirements

### Requirement: Сборка Task Context Pack по идентификатору командной задачи (`task_id`)
`POST /api/v1/context/pack` и `contextpack.Assemble` SHALL поддерживать необязательный параметр `task_id` (UUID задачи из таблицы `tasks`). Когда `task_id` указан, сборщик MUST автоматически включать активные материалы, закрепленные за этой задачей в `task_material_pins`, а также её `pinned_uris`, подставлять привязанную спецификацию задачи (`spec_id` -> `spec_slug`) при отсутствии явного `spec_slug` и использовать `ticket_key`/`title` задачи как резервный поисковый запрос при пустом `query`, соблюдая заданный бюджет `max_bytes` и полную обратную совместимость для запросов без `task_id`.

#### Scenario: Контекст-пак по task_id приоритетно включает пины задачи и связанную спецификацию
- **GIVEN** существует задача `T1` со связанной спецификацией `auth`, записью в `task_material_pins` для материала `M1` и `pinned_uris = ["viking://resources/git/docs/guide.md"]`
- **WHEN** аутентифицированный актор вызывает `POST /api/v1/context/pack` с `{"task_id": "T1", "max_bytes": 60000}`
- **THEN** `control-plane` возвращает HTTP `200 OK`, включает `M1` и `viking://resources/git/docs/guide.md` в начале списка с причиной `"pinned"`, учитывает спецификацию `auth` и соблюдает ограничение суммарного размера `<= 60000` байт

#### Scenario: Несуществующий task_id возвращает 404 Not Found, а запрос без task_id работает по-прежнему
- **GIVEN** `control-plane` содержит активные материалы
- **WHEN** актор вызывает `POST /api/v1/context/pack` с несуществующим UUID `task_id`, а затем вызывает `POST /api/v1/context/pack` без `task_id` с `query = "auth"`
- **THEN** первый запрос возвращает HTTP `404 Not Found`, а второй возвращает HTTP `200 OK` с прежним поведением гибридной сборки

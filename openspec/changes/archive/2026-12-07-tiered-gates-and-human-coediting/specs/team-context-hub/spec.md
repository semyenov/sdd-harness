## ADDED Requirements

### Requirement: Схема хранения gate_level, annotations_json и status_note с паритетом PGStore и MemoryStore
Control-plane MUST хранить `action_pages.gate_level` (`L1|L2|L3`, по умолчанию `L2`), `action_pages.annotations_json` (JSONB) и поддерживать `task_messages.kind = 'status_note'` (неблокирующее L0-уведомление, не генерирующее пробуждающее SSE-событие) в PostgreSQL (`20261207200000_tiered_gates_and_annotations.sql` с `Up` и `Down` + `schema.sql`) и `MemoryStore`, а также сохранять `Annotations` в `WorkflowEvent` для решений `/r/{id}` и `/workflow/decision`.

#### Scenario: Паритет хранения, фильтрации и обратимость миграции PostgreSQL
- GIVEN применена миграция `20261207200000_tiered_gates_and_annotations.sql`
- WHEN создаются `ActionPage` с `gate_level=L1|L2|L3`, фиксируется ответ с `annotations[]`, отправляется `task_messages` с `kind=status_note` и записывается `WorkflowEvent` с `annotations[]`
- THEN `PGStore` и `MemoryStore` возвращают идентичные поля, фильтрация по `gate_level` работает корректно, `ComputeContentSHA256` сохраняет обратную совместимость для дефолтного `L2`, `status_note` не эмитит пробуждающее SSE-событие, а `goose Down` и повторный `RunMigrations` выполняются без ошибок

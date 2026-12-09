# Capability: fix-done-task-lease-cleanup-and-proposals

## ADDED Requirements

### Requirement: Автоматическое освобождение `agent_leases` при завершении или архивации задачи
When задача переводится в статус `done` или `archived` через `UpdateTask`, хранилище SHALL автоматически переводить все связанные активные `agent_leases` в состояние `released` (с очисткой `waiting_page_id`), а страница `/tasks` SHALL не отображать live-бейдж агента у задач в статусе `done` или `archived`.

#### Scenario: Перевод задачи в `done` освобождает ее активный lease
- **GIVEN** существует задача `T` с активным `agent_lease` (`state = waiting_human`)
- **WHEN** вызывается `UpdateTask(T, status=done)`
- **THEN** связанный `agent_lease` переходит в `state = released` с пустым `waiting_page_id`, а `GET /tasks` не рендерит бейдж `Агент · Ждет ответа` на карточке `T`

### Requirement: Понятная индикация зависших `publishing`-предложений на `/proposals`
When предложение находится в статусе `publishing` дольше 5 минут, Web UI `/proposals` SHALL отображать его статус как `Публикация прервана` вместо `Публикуется`.

#### Scenario: Старое предложение со статусом `publishing` помечается как `Публикация прервана`
- **GIVEN** предложение в статусе `publishing`, созданное более 5 минут назад
- **WHEN** запрашивается `GET /proposals`
- **THEN** карточка предложения отображает метку `Публикация прервана`

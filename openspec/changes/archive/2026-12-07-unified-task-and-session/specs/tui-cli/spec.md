# Capability: tui-cli

## ADDED Requirements

### Requirement: CLI Start, Phase, Finish, Page, and Mail MUST Auto-Bind and Sync Server TaskID
Команда `ctx agent start <slug>` (с опциональными `--ticket` и `--project`) MUST при доступном `control-plane` best-effort создавать или находить серверную задачу в `tasks`, резолвить реальный `actor_id` через `/api/v1/me` и сохранять `task_id` в `.ctx/session.json`; команды `ctx agent phase` и `ctx agent finish` MUST best-effort синхронизировать этап и статус этой задачи; команды `ctx agent page` и `ctx agent mail` MUST автоматически подхватывать `task_id` из `.ctx/session.json` при отсутствии явного `--task-id`.

#### Scenario: Start binds task_id and page/mail reuse it automatically
- **GIVEN** запущен `control-plane` и выполнена команда `ctx agent start demo-slug --why "Test"`
- **WHEN** затем вызываются `ctx agent page create --dir <wt>` и `ctx agent mail send --dir <wt> --body "Question"` без явного `--task-id`, а затем `ctx agent phase implement --dir <wt> --spec demo-slug`
- **THEN** созданная задача привязана к `.ctx/session.json`, страница и письмо автоматически прикрепляются к этой задаче, а этап задачи на сервере обновляется до `implement`

### Requirement: Page and Mail Wait Commands MUST Support Long and Unlimited Timeouts
Команды `ctx agent page wait` и `ctx agent mail wait` MUST использовать длительный таймаут по умолчанию (`2h`) и принимать `--timeout 0` (ожидание без ограничения до ответа, закрытия или отмены процесса), чтобы фоновое пробуждение чата не обрывалось через 10 минут.

#### Scenario: Page wait accepts timeout 0 and exits on close or answer
- **GIVEN** опубликована открытая страница действия
- **WHEN** запускается `ctx agent page wait --id <uuid> --timeout 0` и страница получает ответ или закрывается
- **THEN** команда корректно завершается с JSON результата без преждевременного таймаута

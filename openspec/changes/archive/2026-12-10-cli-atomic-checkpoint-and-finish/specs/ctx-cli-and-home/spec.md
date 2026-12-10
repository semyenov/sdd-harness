# Delta Spec: ctx-cli-and-home

## ADDED Requirements

### Requirement: Атомарное ожидание чекпоинта и авто-снимок при финализации в ctx agent

Команда `ctx agent checkpoint create` SHALL поддерживать флаги `--wait` и `--wait-timeout` (алиас `--timeout`, значение по умолчанию `2h`), позволяя после публикации страницы чекпоинта сразу дождаться вердикта человека через существующий SSE/poll механизм без отдельного вызова `ctx agent page wait`. Команда `ctx agent finish` SHALL поддерживать опциональный флаг `--auto-snapshot`, который при отсутствии `--snapshot` детерминированно вычисляет и сохраняет снимок ревью для текущего worktree (а при чистом рабочем дереве продолжает финализацию без снимка) и отклоняет одновременное указание `--auto-snapshot` и `--snapshot`, сохраняя полную обратную совместимость при выключенном `--auto-snapshot`.

#### Scenario: ctx agent checkpoint create с --wait и --wait-timeout ожидает вердикт в одной команде
- **GIVEN** опубликованная страница чекпоинта и тестовый `ctx-serve`, отдающий ответ по SSE или удерживающий страницу в статусе ожидания
- **WHEN** выполняется `ctx agent checkpoint create --stage review --wait --wait-timeout 200ms`
- **THEN** флаг `--wait-timeout` распознается парсером Kong, команда ждет вердикт через существующий wait-механизм и возвращает результат ответа или ошибку таймаута по истечении `--wait-timeout`

#### Scenario: ctx agent finish с --auto-snapshot снимает снимок и отклоняет конфликт с --snapshot
- **GIVEN** git-worktree с активным изменением OpenSpec
- **WHEN** выполняется `ctx agent finish <change> --auto-snapshot --snapshot deadbeef`, а затем `ctx agent finish <change> --auto-snapshot --commit "msg"`
- **THEN** первый вызов завершается ошибкой взаимоисключимости флагов до модификации репозитория, а второй детерминированно вычисляет снимок ревью и успешно финализирует изменение с заполнением `snapshot_sha`

# Design: cli-atomic-checkpoint-and-finish

## 1. `ctx agent checkpoint create --wait --wait-timeout`

- В `AgentCheckpointCreateCmd` (`cmd/ctx/agent_checkpoint.go`) поле `Timeout time.Duration` получает Kong-тег `aliases:"wait-timeout"` при сохранении `default:"2h"`.
- Таким образом, и `--timeout`, и `--wait-timeout` управляют одним и тем же значением `c.Timeout`, а валидация `c.Timeout < 0` покрывает оба флага.
- При `--wait` команда сразу вызывает `waitActionPageWithClient(client, res.ID, c.Timeout)` и возвращает итоговый статус/ответ (в тексте или JSON).

## 2. `ctx agent finish --auto-snapshot`

- В `AgentFinishCmd` (`cmd/ctx/agent_cmd.go`) добавляется булевый флаг `AutoSnapshot bool` с тегом `name:"auto-snapshot"`.
- В `AgentFinishCmd.Run(cli *CLI)`:
  1. Проверяется взаимоисключимость: если `c.AutoSnapshot` и `strings.TrimSpace(c.Snapshot) != ""`, возвращается ошибка до обращения к git или `ctx-serve`.
  2. Если `c.AutoSnapshot` включен и `c.Snapshot` пуст, вызывается `ctxclient.BuildReviewDiffReport(context.Background(), c.Dir, "")`.
  3. Если `report.SnapshotSHA256 != ""`, этот SHA-256 передается в `ctxclient.FinishChangeOptions.SnapshotSHA`. Если worktree чистый (`SnapshotSHA256 == ""`), `SnapshotSHA` остается пустым, и `FinishChange` штатно завершает работу.
  4. Если `BuildReviewDiffReport` вернул ошибку, она возвращается вызывающему (с учетом `--json` вывода ошибки, если флаг `--json` задан).

## 3. Тестирование

- Unit-тесты в `cmd/ctx/agent_atomic_checkpoint_finish_test.go`:
  - Парсинг и выполнение `ctx agent checkpoint create --wait --wait-timeout ...` (успешное ожидание по SSE и таймаут).
  - Отказ при одновременных `--auto-snapshot` и `--snapshot` в `ctx agent finish`.
  - Успешный `ctx agent finish --auto-snapshot` как при наличии изменений (детерминированное снятие снимка и коммит), так и при чистом worktree.
  - Полная совместимость с существующими тестами `cmd/ctx/...`.

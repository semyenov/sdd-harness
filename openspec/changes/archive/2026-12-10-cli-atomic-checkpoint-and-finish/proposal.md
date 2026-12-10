# Proposal: cli-atomic-checkpoint-and-finish

## Why

В текущем агентском цикле публикация чекпоинта и финализация изменения часто требуют нескольких ручных шагов и копирования промежуточных идентификаторов (`page_id`, `snapshot_sha`):

1. В `ctx agent checkpoint create` флаг таймаута называется только `--timeout`, хотя в сценариях оркестрации и документации ожидается явный `--wait-timeout` (с дефолтом `2h`) в связке с `--wait`.
2. В `ctx agent finish` при работе с измененным worktree агенту приходится отдельно вызывать `ctx agent diff`, извлекать SHA-256 снимка и передавать его через `--snapshot`, даже когда требуется детерминированно снять актуальный снимок текущего состояния и сразу финализировать изменение.

## What Changes

- В `ctx agent checkpoint create` (`cmd/ctx/agent_checkpoint.go`):
  - Поддерживается флаг `--wait` совместно с `--wait-timeout` (алиас существующего `--timeout`, значение по умолчанию `2h`), чтобы сразу дожидаться вердикта человека по SSE через существующий механизм `waitActionPageWithClient`.
- В `ctx agent finish` (`cmd/ctx/agent_cmd.go`):
  - Добавляется опциональный флаг `--auto-snapshot`, который при пустом `--snapshot` детерминированно вычисляет и сохраняет снимок ревью через `ctxclient.BuildReviewDiffReport` и передает полученный `SnapshotSHA256` в `ctxclient.FinishChange` (а при чистом рабочем дереве продолжает финализацию без ошибки).
  - Одновременная передача `--auto-snapshot` и непустого `--snapshot` отклоняется с явной ошибкой валидации.
  - Без `--auto-snapshot` поведение `ctx agent finish` остается полностью обратно совместимым.

## Impact

- Зона изменений ограничена `openspec/changes/cli-atomic-checkpoint-and-finish/` и `cmd/ctx/`.
- Новых зависимостей, миграций БД или изменений серверного API не требуется.

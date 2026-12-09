---
wave: 1
depends_on: []
owned_paths:
  - internal/ctxclient/checkpoint.go
  - internal/ctxclient/checkpoint_task_sync_test.go
---
# Proposal: Автозаполнение описания и заголовка задачи из proposal.md при публикации чекпоинта (auto-sync-task-description-from-proposal)

## Why

При старте фичи (`ctx agent start <slug>`) файл `proposal.md` еще не заполнен (пустой шаблон), поэтому задача в CTX Hub создается с `title = <slug>` и пустым `description = ""`. После того как агент заполняет `proposal.md` и публикует чекпоинт (`ctx agent checkpoint create`), карточка задачи `/t/{id}` и список `/tasks` продолжают показывать заглушку «Описание задачи не указано».

## What Changes

- В `PublishCheckpoint` (`internal/ctxclient/checkpoint.go`):
  - Если у чекпоинта есть `TaskID` и в каталоге изменения есть `proposal.md`, извлечь человекочитаемый заголовок (`# Proposal: ...` без префикса `Proposal:` и суффикса `(<slug>)`) и описание (секции `## Why` и `## What Changes` без YAML frontmatter, ограниченное разумным лимитом).
  - Best-effort загрузить задачу через `client.GetTask(ctx, taskID)` и, если `Description` пустое (или `Title` совпадает со `slug`), обновить задачу через `client.PatchTask(ctx, taskID, ...)`.
  - Ошибки best-effort обновления задачи не должны ломать публикацию чекпоинта.
- Добавить unit-тесты в `internal/ctxclient/checkpoint_task_sync_test.go` на парсинг `proposal.md` (с YAML frontmatter), обновление пустого описания/slug-заголовка и сохранение уже заданного вручную описания.

## Impact

- Все новые задачи, проходящие через `ctx agent checkpoint create`, автоматически получают понятный заголовок и описание на `/tasks` и `/t/{id}` без дополнительных действий от человека или агента.

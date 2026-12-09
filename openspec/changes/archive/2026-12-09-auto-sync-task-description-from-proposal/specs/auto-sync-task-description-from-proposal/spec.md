# Specification: auto-sync-task-description-from-proposal

## ADDED Requirements

### Requirement: Автозаполнение заголовка и описания задачи из proposal.md при публикации чекпоинта
При публикации чекпоинта (`PublishCheckpoint`) с привязанной задачей `TaskID` клиент `internal/ctxclient` MUST best-effort извлекать человекочитаемый заголовок и описание (`## Why` и `## What Changes`, без YAML frontmatter) из `openspec/changes/<change>/proposal.md` и обновлять задачу через `PATCH /api/v1/tasks/{id}`, если описание задачи пусто или заголовок совпадает со slug изменения. Уже заполненное вручную описание задачи MUST NOT перезаписываться.

#### Scenario: Пустое описание и slug-заголовок задачи заполняются из proposal.md
- WHEN вызывается `PublishCheckpoint` для изменения с `proposal.md` (содержащим YAML frontmatter, `# Proposal: ...`, `## Why`, `## What Changes`) и у привязанной задачи `Title == slug` и `Description == ""`
- THEN клиент отправляет `PATCH /api/v1/tasks/{id}` с очищенным заголовком и описанием без YAML frontmatter

#### Scenario: Уже заполненное описание задачи не перезаписывается
- WHEN вызывается `PublishCheckpoint` и у привязанной задачи уже заданы кастомный `Title` и непустой `Description`
- THEN клиент не вызывает `PATCH /api/v1/tasks/{id}`

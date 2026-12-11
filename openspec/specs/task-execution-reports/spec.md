# Возможность: task-execution-reports

Автоматическая публикация отчета о выполнении при закрытии задачи, поддержка CLI через `ctx agent close` и детерминированная сверка смерженных задач в статусе `in_review`.

## ADDED Requirements

### Requirement: Форматирование отчета о выполнении в структурированный Markdown

`FormatExecutionReportMarkdown` MUST форматировать `ExecutionReport` в структурированную строку Markdown, содержащую SHA коммита, сводку, список измененных файлов и список пройденных проверок, когда эти поля заполнены.

#### Scenario: Полный отчет о выполнении отображает все разделы
- **GIVEN** структура `ExecutionReport` с заполненными `CommitSHA`, `Summary`, `FilesChanged` и `ChecksPassed`
- **WHEN** вызывается `FormatExecutionReportMarkdown(r)`
- **THEN** возвращаемый Markdown содержит SHA коммита, сводку, каждый измененный файл и каждую пройденную проверку

#### Scenario: Пустой отчет о выполнении возвращает пустую строку
- **GIVEN** структура `ExecutionReport`, в которой все поля пусты или содержат только пробельные символы
- **WHEN** вызывается `FormatExecutionReportMarkdown(r)`
- **THEN** возвращаемая строка пуста

### Requirement: Публикация отчета о выполнении при закрытии задачи через PATCH /api/v1/tasks/{id}

Когда `PATCH /api/v1/tasks/{id}` обновляет статус задачи на `done` и включает непустой `execution_report`, сервер MUST публиковать структурированное сообщение задачи `task_message` (`kind="status_note"`, `to_address="team@all"`) в ветку задачи и генерировать событие ленты времени.

#### Scenario: Закрытие задачи с execution_report публикует task_message
- **GIVEN** существующая задача в статусе `in_progress`
- **WHEN** вызывается `PATCH /api/v1/tasks/{id}` с `status: "done"` и заполненным `execution_report`
- **THEN** статус задачи меняется на `done`, а `GET /api/v1/tasks/{id}/messages` содержит сообщение `status_note` с `to_address="team@all"` и отформатированным отчетом о выполнении

#### Scenario: Обновление задачи без перевода в done не публикует отчет о выполнении
- **GIVEN** существующая задача в статусе `in_progress`
- **WHEN** вызывается `PATCH /api/v1/tasks/{id}` с `status: "in_review"` и полем `execution_report`
- **THEN** сообщение `task_message` с отчетом о выполнении не публикуется в ветку задачи

### Requirement: CLI ctx agent close собирает файлы коммита и закрывает задачу

Команда `ctx agent close` MUST определять список измененных файлов целевого коммита с помощью `git diff-tree --no-commit-id --name-only -r <sha>` и отправлять `PATCH /api/v1/tasks/{id}` с `status: "done"` и `execution_report`.

#### Scenario: Закрытие задачи по ключу тикета с коммитом и проверками
- **GIVEN** git-репозиторий с коммитом, изменяющим файлы, и задача в CTX Hub с ключом тикета `SDD-42`
- **WHEN** выполняется `ctx agent close --task SDD-42 --commit HEAD --summary "Done" --checks "go test -race,arch check"`
- **THEN** CLI находит задачу `SDD-42`, считывает измененные файлы из git и отправляет `PATCH /api/v1/tasks/{id}` с `status: "done"` и заполненным `execution_report`

### Requirement: Детерминированная сверка смерженных задач в статусе in_review

`ReconcileMergedInReviewTasks` MUST выявлять slug-идентификаторы задач в статусе `in_review`, которые уже существуют в `openspec/changes/archive/` (точное совпадение или с префиксом даты `<YYYY-MM-DD>-<slug>`) или встречаются в заголовках смерженных коммитов в `main`.

#### Scenario: Slug задачи в статусе in_review, присутствующий в архивных slug, возвращается с источником archive
- **GIVEN** `inReviewSlugs: ["my-feature", "still-open"]` и `archivedSlugs: ["2026-12-10-my-feature"]`
- **WHEN** вызывается `ReconcileMergedInReviewTasks`
- **THEN** результат содержит `ReconcileCandidate` с `Slug: "my-feature"` и `Source: "archive"` и не содержит `"still-open"`

#### Scenario: Slug задачи в статусе in_review, присутствующий в заголовках смерженных коммитов, возвращается с источником git_log
- **GIVEN** `inReviewSlugs: ["auth-fix"]`, пустой список `archivedSlugs` и `mergedCommitSubjects: ["feat(auth): implement auth-fix"]`
- **WHEN** вызывается `ReconcileMergedInReviewTasks`
- **THEN** результат содержит `ReconcileCandidate` с `Slug: "auth-fix"` и `Source: "git_log"`

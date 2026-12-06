# Capability: tui-cli

## ADDED Requirements

### Requirement: Команды публикации и чтения страниц действий в ctx agent page
The `ctx agent` CLI namespace SHALL provide `ctx agent page create`, `ctx agent page get`, and `ctx agent page list` so an agent in any SDD phase can publish an immutable action page (via single-line flags, `--input`, or `--input-file`), return the full `page_url` to the user in chat, and read back the recorded human choice.

#### Scenario: Публикация страницы через --input-file и чтение ответа через ctx agent page
- **GIVEN** запущенный `control-plane` и JSON-файл описания страницы с заголовком, Markdown-текстом и вариантами выбора
- **WHEN** агент выполняет `ctx agent page create --input-file <path>` и после ответа человека выполняет `ctx agent page get --id <uuid>`
- **THEN** `create` печатает JSON с `id`, `content_sha256`, `status: "open"` и полным `page_url` вида `<base_url>/p/<id>`, а `get` возвращает записанный `response` с выбранными вариантами и комментарием.

#### Scenario: Однострочный вызов ctx agent page разрешен политикой harnessd во всех фазах
- **GIVEN** рабочая сессия `harnessd` в фазе `spec`, `implement` или `review`
- **WHEN** агент вызывает однострочную команду `ctx agent page create ...` или `ctx agent page get --id <uuid>`
- **THEN** `PolicyEngine` распознает ее как чистую команду `ctx agent` и разрешает выполнение без обхода SDD-ворот.

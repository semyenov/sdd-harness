# Design: Автозаполнение описания задачи из proposal.md

- Хелпер `extractTaskSummaryFromProposal(rawMD, changeSlug string) (title, description string)`:
  - Снимает ведущий YAML frontmatter (`--- ... ---`), если есть.
  - Из первой строки `# ...` извлекает заголовок: снимает префикс `Proposal:` (без учета регистра) и хвостовой `(<changeSlug>)`.
  - Из секций `## Why` и `## What Changes` собирает компактное Markdown-описание (до 2000 рун), игнорируя пустые/шаблонные заглушки (`TODO`, `TBD`, `...`).
- Хелпер `syncTaskSummaryFromProposalBestEffort(ctx, client, dir, changeSlug, taskID)`:
  - Вызывается в `PublishCheckpoint` после успешного `POST /api/v1/pages`, если `taskID != ""`.
  - Читает `openspec/changes/<changeSlug>/proposal.md`, вызывает `client.GetTask(ctx, taskID)`.
  - Если `strings.TrimSpace(task.Description) == ""` -> заполняет `Description`.
  - Если `strings.TrimSpace(task.Title) == ""` или `strings.EqualFold(strings.TrimSpace(task.Title), changeSlug)` -> заполняет `Title`.
  - Если нечего обновлять (у задачи уже есть описание и не-slug заголовок) -> `PatchTask` не вызывается.
- Верификация: unit-тесты в `internal/ctxclient/checkpoint_task_sync_test.go` с мок-сервером `httptest.NewServer`.

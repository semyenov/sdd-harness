# Proposal: Строгие контракты CLI ctx agent (SDD-19)

## Why

При использовании неинтерактивных команд `ctx agent` автономными ИИ-агентами выявились три пробела в контрактах CLI:

1. `ctx agent start <slug>` позволяет запускать фичу без `--why` (или с пустым/пробельным значением), из-за чего в `proposal.md` и командной задаче создаются пустые описания без контекста проблемы.
2. `ctx agent propose` и `ctx agent proposal create` не возвращают прямую каноническую ссылку `<baseURL>/proposals/<id>`: `ctx agent propose` печатает только общий список `/proposals`, `ctx agent proposal create` не печатает ссылку вообще, а в режиме `--json` обе команды не содержат поля `url`. Кроме того, требование обязательности `--body` или `--body-file` не закреплено единой спецификацией для обеих команд.
3. Отсутствует команда ожидания решения человека по предложению (`ctx agent proposal wait`), аналогичная `ctx agent page wait`. Агентам приходится вручную опрашивать `ctx agent proposal list`, что приводит к лишним запросам и хрупкой логике ожидания.

## What Changes

1. **Обязательный `--why` в `ctx agent start`**:
   - Флаг `--why` становится обязательным и непустым (после `strings.TrimSpace`) для `ctx agent start`.
   - При отсутствии или пробельном значении команда завершается с ненулевым кодом возврата до создания worktree, OpenSpec-каркаса и сетевых вызовов.
2. **Обязательное тело и канонический URL в `ctx agent propose` и `ctx agent proposal create`**:
   - Закрепить единый строгий контракт: для обеих команд обязателен ровно один непустой источник содержимого -- `--body` или `--body-file` (взаимоисключающие, с лимитом размера файла 512 KiB, без stdin `"-"`).
   - В человекочитаемом выводе обеих команд выводить прямую каноническую ссылку `<baseURL>/proposals/<id>`.
   - В режиме `--json` обеих команд возвращать JSON-объект со всеми полями `ProposalRecord` и дополнительным полем `"url": "<baseURL>/proposals/<id>"`.
3. **Команда `ctx agent proposal wait <id> [--timeout 10m] [--json]`**:
   - Добавить подкоманду `wait` в `AgentProposalCmd`.
   - Подписка на события Control Plane (`SSE` через `StreamEvents` на `proposal.approved` и `proposal.rejected`) в сочетании с начальной проверкой, периодическим fallback-опросом и финальной проверкой на границе таймаута (по образцу `AgentPageWaitCmd`).
   - При переходе предложения в `approved` -- код возврата `0`.
   - При переходе в `rejected` -- ненулевой код возврата и вывод причины отклонения (`reason`).
   - Поддержка `--timeout` (по умолчанию `10m`, `0` -- без ограничения, отрицательное значение -- ошибка) и `--json`.
   - Добавить endpoint `GET /api/v1/proposals/{id}` в Control Plane (Huma v2) и метод `GetProposal(ctx, id)` в `internal/ctxclient` для точечного чтения статуса предложения без загрузки всего списка.

## Impact

- Затрагиваемые области:
  - `cmd/ctx/agent_cmd.go` (`AgentStartCmd`, `AgentProposalCmd`)
  - `cmd/ctx/agent_journal.go` (`AgentProposeCmd`, `resolveProposalBody`)
  - `cmd/ctx/spec_proposal_cmd.go` (`ProposalCreateCmd`)
  - `cmd/ctx/agent_proposal_wait.go` (новая подкоманда `AgentProposalWaitCmd`)
  - `internal/ctxclient/client.go` (`GetProposal`)
  - `internal/server/` (Huma v2 endpoint `GET /api/v1/proposals/{id}` и OpenAPI/hubclient при необходимости)
- Обратная совместимость:
  - `ctx agent start` без `--why` начнет возвращать ошибку (намеренное ужесточение контракта SDD-19).
  - В `--json` у `ctx agent propose` и `ctx agent proposal create` добавляется поле `url` без удаления существующих полей `ProposalRecord`.

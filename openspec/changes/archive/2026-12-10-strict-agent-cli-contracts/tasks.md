# Tasks: Строгие контракты CLI ctx agent (SDD-19)

- [x] 1. Добавить Huma v2 endpoint `GET /api/v1/proposals/{id}` в Control Plane (`internal/server/`) и метод `GetProposal(ctx, id)` в `internal/ctxclient/client.go`, покрыть тестами.
- [x] 2. Сделать `--why` обязательным и непустым (с проверкой `strings.TrimSpace`) в `AgentStartCmd` (`cmd/ctx/agent_cmd.go`), добавить автотесты на отсутствие и пробельное значение `--why`.
- [x] 3. Обновить вывод `AgentProposeCmd` (`cmd/ctx/agent_journal.go`) и `ProposalCreateCmd` (`cmd/ctx/spec_proposal_cmd.go`): возвращать каноническую ссылку `<baseURL>/proposals/<id>` в текстовом режиме и поле `url` в `--json`, сохранив строгую проверку `--body`/`--body-file`.
- [x] 4. Реализовать `ctx agent proposal wait <id> [--timeout 10m] [--json]` (`cmd/ctx/agent_proposal_wait.go`, регистрация в `AgentProposalCmd` в `cmd/ctx/agent_cmd.go`) с подпиской на SSE (`proposal.approved`, `proposal.rejected`), fallback-поллингом, обработкой сигналов и кодами возврата (0 для `approved`, ненулевой + причина для `rejected` и таймаута).
- [x] 5. Написать герметичные автотесты для всех сценариев OpenSpec в `cmd/ctx/` (включая SSE-тесты для `proposal wait`) и проверить существующие тесты (`cmd/ctx/agent_journal_test.go`, `cmd/ctx/main_test.go`).
- [x] 6. Выполнить полную верификацию: `make check` и `ctx agent arch check --dir .`.

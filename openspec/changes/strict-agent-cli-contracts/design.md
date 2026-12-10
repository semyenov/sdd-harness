# Design: Строгие контракты CLI ctx agent (SDD-19)

## Архитектурный обзор

Изменение затрагивает клиентский бинарник `cmd/ctx`, клиентскую библиотеку `internal/ctxclient` и read-only endpoint в `cmd/ctx-serve` (Huma v2 REST API). Все компоненты реализуются на чистом Go без сторонних зависимостей.

## 1. Обязательный `--why` в `ctx agent start`

В `cmd/ctx/agent_cmd.go`:
- В структуре `AgentStartCmd` добавить Kong-тег `required:""` на поле `Why`.
- В начале `AgentStartCmd.Run(cli *CLI)` проверять `strings.TrimSpace(c.Why) == ""`. Если строка пуста или состоит только из пробелов, возвращать ошибку (`флаг --why обязателен и не должен быть пустым`) до вызова `ctxclient.StartFeature(...)`.
- Это гарантирует fail-fast поведение как при парсинге аргументов Kong, так и при прямом вызове `Run` в тестах или с `--why "   "`.

## 2. Единый контракт вывода и валидации для `ctx agent propose` и `ctx agent proposal create`

В `cmd/ctx/agent_journal.go` (`AgentProposeCmd`) и `cmd/ctx/spec_proposal_cmd.go` (`ProposalCreateCmd`):
- Обе команды используют общую функцию `resolveProposalBody(c.Body, c.BodyFile)`:
  - Запрещает одновременную передачу `--body` и `--body-file`.
  - Требует наличие хотя бы одного непустого источника.
  - Проверяет файл `--body-file` через `readBoundedBodyFile` (не каталог, не `"-"`, не пустой после trim, размер <= 512 KiB).
- Каноническая ссылка предложения формируется через `buildPageURL(client.BaseURL, "/proposals/"+url.PathEscape(rec.ID))`.
- Для `--json` вводится единая обертка:
  ```go
  type proposalCLIOutput struct {
      *store.ProposalRecord
      URL string `json:"url,omitempty"`
  }
  ```
  Благодаря встраиванию `*store.ProposalRecord` сохраняются все существующие JSON-поля (`id`, `kind`, `status`, `title`, `body_text`, `blob_sha256`, `reason` и др.) и добавляется поле `"url"`.
- В текстовом режиме обе команды печатают:
  ```text
  Создано предложение <id> (kind=<kind>, status=<status>, sha256=<short_sha>): <title>
  Ссылка: <baseURL>/proposals/<id>
  ```

## 3. Команда `ctx agent proposal wait <id> [--timeout 10m] [--json]`

### 3.1. Серверный API и `ctxclient`

Сейчас Control Plane предоставляет `GET /api/v1/proposals` (список) и `POST /api/v1/proposals/{id}/approve|reject`, но не имеет `GET /api/v1/proposals/{id}`.
- Добавить Huma v2 endpoint `GET /api/v1/proposals/{id}`:
  - Авторизация аналогична `GET /api/v1/proposals`.
  - Возвращает `store.ProposalRecord` (200 OK) или 404 Not Found, если предложение не найдено.
- Добавить метод `func (c *Client) GetProposal(ctx context.Context, id string) (*store.ProposalRecord, error)` в `internal/ctxclient/client.go`, вызывающий `GET /api/v1/proposals/<id>`.

### 3.2. Поведение CLI `AgentProposalWaitCmd`

В `cmd/ctx/agent_cmd.go` добавить `Wait AgentProposalWaitCmd` в `AgentProposalCmd`.
Структура команды (в `cmd/ctx/agent_proposal_wait.go`):
```go
type AgentProposalWaitCmd struct {
    ID      string        `arg:"" help:"Идентификатор предложения"`
    Timeout time.Duration `default:"10m" help:"Максимальное время ожидания решения (0 -- ждать без ограничения)"`
    JSON    bool          `name:"json" help:"Вывести итоговое состояние предложения в формате JSON"`
}
```

Алгоритм работы (по образцу `AgentPageWaitCmd` в `cmd/ctx/agent_page.go`):
1. Валидация входных данных:
   - `strings.TrimSpace(c.ID)` не пустой; иначе ошибка до сетевых вызовов.
   - `c.Timeout < 0` -> ошибка `флаг --timeout не может быть отрицательным`.
2. Контекст ожидания:
   - `signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)`.
   - Если `c.Timeout > 0`, оборачивается в `context.WithTimeout(sigCtx, c.Timeout)`.
3. Начальная проверка (fast-path):
   - Вызов `client.GetProposal(waitCtx, id)`.
   - Если статус уже терминальный (`approved` или `rejected`), немедленно сформировать результат и завершить команду.
   - Если сервер вернул 401/403/404, немедленно вернуть ошибку.
4. Параллельное ожидание:
   - Горутина fallback-опроса с тикером `2s` (на случай пропущенного SSE-события или временного разрыва).
   - Подписка на SSE через `client.StreamEvents(waitCtx, ctxclient.SSEOptions{...})`:
     - При `SSEConnected` -- перепроверка статуса (`checkTerminal`).
     - При `SSEDisconnected` с терминальной ошибкой -- сохранение ошибки и отмена `waitCtx`.
     - При `OnEvent`: если `ev.Kind == contracts.EventProposalApproved || ev.Kind == contracts.EventProposalRejected` и `strings.EqualFold(strings.TrimSpace(ev.EntityID), id)` -- немедленный вызов `checkTerminal`.
5. Финальная проверка на границе таймаута:
   - Если `waitCtx` завершился без зафиксированного результата, выполнить короткий `GetProposal` (таймаут 3s) для исключения гонки на границе таймаута.
6. Форматирование вывода и коды возврата:
   - Терминальные статусы:
     - `contracts.ProposalApproved`:
       - Если `--json`: вывести `proposalCLIOutput` (с полем `url`) в `stdout`.
       - Иначе: вывести краткую сводку (`Предложение <id> утверждено: <title>` и `Ссылка: <url>`) в `stdout`.
       - Вернуть `nil` (код возврата `0`).
     - `contracts.ProposalRejected`:
       - Причина: `strings.TrimSpace(rec.Reason)` (если пусто -- `"причина не указана"`).
       - Если `--json`: вывести `proposalCLIOutput` (с полями `status: "rejected"`, `reason`, `url`) в `stdout`.
       - Вернуть ошибку вида `предложение <id> отклонено: <reason>` (ненулевой код возврата).
   - Прерывание / таймаут:
     - Если `c.Timeout == 0`: вернуть ошибку `ожидание решения по предложению <id> прервано`.
     - Иначе: вернуть ошибку `таймаут ожидания решения по предложению <id> (<timeout>)`.

## Безопасность и тестирование

- В логах и ошибках не выводятся токены или секреты, только ID предложения, статус, ссылка и причина отклонения.
- Все CLI-тесты герметичны (`httptest.NewServer`, `t.TempDir()`, `CTX_HOME`), не обращаются к хостовому `~/.ctx`.
- Покрываются unit- и интеграционными тестами каждый OpenSpec `Scenario:` (обязательный `--why`, `--body`/`--body-file`, канонический URL в text/JSON, `proposal wait` для `approved`, `rejected` с причиной, уже терминального статуса, SSE-события, таймаута и 404).

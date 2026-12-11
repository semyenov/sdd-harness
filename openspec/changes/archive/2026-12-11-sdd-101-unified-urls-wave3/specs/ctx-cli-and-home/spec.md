# Дельта-спецификация: ctx-cli-and-home

## ADDED Requirements

### Requirement: Единые канонические браузерные адреса в CLI, ctxclient и TUI inlinehelper
Клиентские команды `cmd/ctx` (`ctx agent page`, `ctx agent mail`, `ctx agent handoff`, `ctx agent propose`, `ctx proposal create`, `ctx agent spec get`, `ctx spec get`, `ctx team decision`, `ctx open`, `ctx status`), клиент `internal/ctxclient` и интерактивный помощник `internal/tui/inlinehelper` MUST формировать и выводить единые канонические браузерные URL через `internal/contracts` (`JoinBaseURL` и канонические пути от CTX Hub), точно совпадающие с адресом кнопки "Скопировать ссылку" (`data-copy-url`) в Web UI:
- команды `ctx agent page`, `ctx agent mail`, `ctx agent handoff` и `ctx agent propose` MUST объединять `client.BaseURL` с каноническим путем, полученным от CTX Hub (или построенным через `internal/contracts` с безопасным глобальным fallback для legacy-записей без `project_id`);
- команды `ctx agent spec get <slug>` и `ctx spec get <slug>` MUST включать канонический браузерный адрес в поле `spec_url` в режиме `--json` и в строку `Ссылка: <spec_url>` в текстовом выводе;
- команда `ctx open [section]` MUST поддерживать глобальные разделы (`inbox`, `projects`, `team`, всегда в корне) и scoped-разделы (`tasks`, `specs`, `proposals`, `adrs`, `architecture`, `agents`, `events`, `timeline`), учитывая флаги `--project`, `--repo`, `--all-repos` и локальный контекст `ctxclient.ResolveRepoID` (для `timeline` -- проектный путь `/<project>/timeline`, при отсутствии валидного локального контекста -- безопасный откат к корневому разделу `/<section>`);
- TUI `internal/tui/inlinehelper` MUST формировать ссылки на спецификации, предложения, задачи и страницы действий через канонические адреса `internal/contracts` / ответы API с безопасным fallback для legacy-записей.

#### Scenario: Команды ctx agent page, mail, handoff, propose и spec get выводят канонический URL, совпадающий с Web UI
- **GIVEN** настроенный профиль `CTX_HOME` в `t.TempDir()` с базовым URL `https://hub.internal` и тестовый CTX Hub, возвращающий канонические пути для проекта `payments` и репозитория `payments/ledger`
- **WHEN** выполняются `ctx agent page create`, `ctx agent mail send`, `ctx agent handoff create`, `ctx agent propose` и `ctx agent spec get checkout-api --json`
- **THEN** каждая команда выводит полный канонический браузерный URL (`https://hub.internal/payments/pages/<id>`, `https://hub.internal/payments/tasks/SDD-25#msg-<id>`, `https://hub.internal/payments/tasks/SDD-25#handoff-<id>`, `https://hub.internal/payments/proposals/<id>`, а в `spec get --json` поле `spec_url = "https://hub.internal/payments/ledger/specs/checkout-api"`), полностью совпадающий с `data-copy-url` в Web UI.

#### Scenario: Команда ctx open учитывает активный локальный проект или репозиторий и сохраняет глобальные разделы
- **GIVEN** временный репозиторий в `t.TempDir()` с `openspec/architecture.yaml` (`repo_id: payments/ledger`) и профилем `https://hub.internal`
- **WHEN** выполняются `ctx open tasks --print-only`, `ctx open timeline --print-only`, `ctx open inbox --print-only`, `ctx open projects --print-only`, `ctx open specs --project payments --print-only` и `ctx open tasks --all-repos --print-only`
- **THEN** команды выводят `https://hub.internal/payments/ledger/tasks`, `https://hub.internal/payments/timeline`, `https://hub.internal/inbox`, `https://hub.internal/projects`, `https://hub.internal/payments/specs` и `https://hub.internal/tasks` соответственно.

#### Scenario: TUI inlinehelper формирует канонические ссылки ресурсов с безопасным fallback для legacy-записей
- **GIVEN** модель `inlinehelper.Model` с базовым URL `https://hub.internal`, репозиторной спецификацией `payments/ledger` (`checkout-api`), предложением в проекте `payments` и legacy-предложением без `project_id`
- **WHEN** вычисляются браузерные ссылки карточек через `canonicalReviewURL`
- **THEN** репозиторная спецификация получает `https://hub.internal/payments/ledger/specs/checkout-api`, проектное предложение получает `https://hub.internal/payments/proposals/<id>`, а legacy-предложение без проекта безопасно получает `https://hub.internal/proposals/<legacy-id>` без паники и битых `//` путей.

### Requirement: Поле web_url в инструментах Streamable HTTP MCP и fail-closed валидация базового URL
Сервер `ctx-serve` (`cmd/ctx-serve/main.go`) и Streamable HTTP MCP-сервер (`internal/mcp/server.go`) MUST поддерживать необязательную настройку публичного базового URL хаба (`CTX_PUBLIC_URL` / `sddmcp.Options{PublicBaseURL}`) и включать каноническое поле `web_url` в структурированные ответы MCP-инструментов, сформированное строго через `internal/contracts` и `contracts.JoinBaseURL`:
- `sdd_get_spec` MUST возвращать `web_url` для репозиторной (`/<project>/<repo>/specs/<slug>`) или глобальной (`/specs/<slug>`) спецификации;
- `sdd_get_adr` и `sdd_list_adrs` MUST возвращать `web_url` для платформенного (`/<project>/adrs/<id>`) и сервисного (`/<project>/<repo>/adrs/<id>`) ADR;
- `sdd_get_context_pack` и `sdd_search_context` MUST заполнять `web_url` у возвращаемой спецификации, ADR и сопоставленных элементов материалов/поиска при наличии валидного сопоставления в хранилище;
- при заданном `CTX_PUBLIC_URL` `web_url` MUST быть абсолютным URL (`https://<host><canonical_path>`), а при пустом `CTX_PUBLIC_URL` -- валидным каноническим относительным путем (`<canonical_path>`);
- `contracts.JoinBaseURL`, CLI `ctx open` и конфигурация `CTX_PUBLIC_URL` / MCP MUST в режиме fail-closed отклонять невалидный базовый URL (схемы кроме `http`/`https`, наличие userinfo, пустой host, непустые query/fragment) и невалидные пути (`//evil`, `..`, `\`, управляющие символы), никогда не допуская open-redirect или утечки учетных данных в URL.

#### Scenario: Инструменты MCP возвращают каноническое поле web_url с учетом CTX_PUBLIC_URL
- **GIVEN** экземпляр MCP-сервера `sddmcp.NewHandlerWithOptions` с `PublicBaseURL = "https://hub.internal"` (и отдельно с пустым `PublicBaseURL`), зарегистрированным репозиторием `payments/ledger`, спецификацией `checkout-api`, платформенным ADR и сервисным ADR
- **WHEN** авторизованный клиент вызывает `sdd_get_spec`, `sdd_get_adr`, `sdd_list_adrs`, `sdd_get_context_pack` и `sdd_search_context`
- **THEN** при заданном `PublicBaseURL` ответы содержат абсолютные канонические `web_url` (`https://hub.internal/payments/ledger/specs/checkout-api`, `https://hub.internal/payments/adrs/<plat-id>`, `https://hub.internal/payments/ledger/adrs/<svc-id>`), совпадающие с Web UI и CLI, а при пустом `PublicBaseURL` -- соответствующие канонические относительные пути без ведущих двойных слэшей.

#### Scenario: JoinBaseURL, ctx open и MCP отклоняют невалидный базовый URL, userinfo и попытки open-redirect
- **GIVEN** некорректные входные данные: `baseURL = "https://user:pass-token/hub"` (userinfo в URL), `baseURL = "javascript:alert(1)"`, `baseURL = "ftp://hub.internal"`, `canonicalPath = "//evil.example/tasks"`, `canonicalPath = "/payments/../secret"` и неизвестный раздел в `ctx open`
- **WHEN** вызываются `contracts.JoinBaseURL`, `ctx open --print-only` и валидация `CTX_PUBLIC_URL` в `ctx-serve` / `sddmcp`
- **THEN** каждая некорректная комбинация завершается явной ошибкой fail-closed, не формирует битый или внешний URL и не раскрывает переданные учетные данные.

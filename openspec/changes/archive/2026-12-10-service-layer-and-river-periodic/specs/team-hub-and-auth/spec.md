## ADDED Requirements

### Requirement: Доменный сервисный слой `internal/service` для создания предложений
Пакет `internal/service` SHALL предоставлять `ProposalService`, принимающий узкие зависимости (`store.SpecProposalStore`, `store.EventStreamStore`, интерфейс записи аудита и `*security.Scanner`) без зависимости от полного `store.Repository`. Метод `ProposalService.CreateProposal` MUST обеспечивать единую доменную логику создания предложений: запрещать роль `viewer` (RBAC), выполнять fail-closed сканирование секретов и маскирование PII через `SanitizeForIngestion`, валидировать `ProposalKind` (`decision`, `note`, `spec_delta`, по умолчанию `note`), сохранять `repo_id` через `CreateProposalForRepo`, записывать `AuditEvent` (`proposal.created`) и публиковать событие `proposal_created` через `AppendEvent`. Компонент `service` SHALL быть зарегистрирован в `openspec/architecture.yaml` с разрешенным импортом из `api` и `mcp`.

#### Scenario: Создание предложения через `ProposalService` с маскированием PII, `repo_id`, аудитом и событием
- **GIVEN** `ProposalService` инициализирован с узкими интерфейсами хранилища и рабочим `security.Scanner`
- **WHEN** актор с ролью `member` вызывает `CreateProposal` с `repo_id = "org/app"`, пустым `Kind` и текстом, содержащим email-адрес
- **THEN** предложение сохраняется с `kind = "note"`, `repo_name = "org/app"` и замаскированным `[REDACTED:EMAIL]`, записывается `AuditEvent` с `HookEvent = "proposal.created"` и публикуется `contracts.EventProposalCreated`

#### Scenario: Отказ `ProposalService` для `viewer`, секретов и невалидного `ProposalKind`
- **GIVEN** `ProposalService` с `security.Scanner`
- **WHEN** `CreateProposal` вызывается актором с ролью `viewer`, или с секретом в заголовке/теле, или с неподдерживаемым `ProposalKind`
- **THEN** вызов завершается соответствующей доменной ошибкой (`ErrForbidden`, `ErrSecretDetected`, `ErrInvalidInput`) без создания записи в хранилище

### Requirement: Периодические River-воркеры watchdog и backup для многорепличного `ctx-serve`
Пакет `internal/jobs` SHALL предоставлять River-воркеры `WatchdogPeriodicWorker` и `BackupPeriodicWorker` с аргументами `WatchdogPeriodicArgs` и `BackupPeriodicArgs`, реализующими `river.JobArgs` и уникальность `UniqueOpts`, а также конструкторы `river.NewPeriodicJob` (`NewWatchdogPeriodicJob`, `NewBackupPeriodicJob`) для безопасного исполнения периодических проверок OpenViking watchdog и резервного копирования PostgreSQL при запуске более одной реплики `ctx-serve`.

#### Scenario: Регистрация и выполнение `WatchdogPeriodicWorker` и `BackupPeriodicWorker`
- **GIVEN** `WatchdogPeriodicWorker` и `BackupPeriodicWorker` сконфигурированы с функциями выполнения `Run` и зарегистрированы в `river.Workers`
- **WHEN** выполняются `Work(ctx, job)` для обоих воркеров и создаются периодические задачи через `NewWatchdogPeriodicJob` и `NewBackupPeriodicJob`
- **THEN** оба воркера вызывают свои `Run`-обработчики и возвращают ошибку при отсутствии `Run`, а аргументы задач имеют непустые `Kind()` и дедупликацию `UniqueOpts.ByPeriod > 0`

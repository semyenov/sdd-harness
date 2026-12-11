# Delta Spec: sources-and-personal-connectors

## MODIFIED Requirements

### Requirement: Сверка жизненного цикла Git-материалов и спецификаций по полному снимку коммита
При каждом успешном запуске `gitsource.Sync` пакет `internal/sources/git` SHALL формировать множество актуальных путей `presentPaths` (и активных slug спецификаций `baselineSlugs` / `activeSpecSlugs`) из списка файлов целевого коммита (`git ls-tree -r --name-only <commit_sha>`) строго после применения `matchesAllowlist` и проверки `!ignorer.Match` (`.ctxignore`), но до fail-closed сканирования секретов. Если ранее синхронизированный активный материал данного `source_id` отсутствует в `presentPaths` (файл удален из коммита, исключен правилом `.ctxignore` или выведен из `allowlist`), индексатор MUST отозвать этот материал без физического удаления истории ревизий в PostgreSQL. Если отозванный материал соответствовал спецификации `(repo_name, slug)` и данный `slug` больше не представлен ни одним активным файлом в `presentPaths` этого источника, спецификация MUST быть переведена в статус `superseded`, а открытые Action Pages `spec_approve` для `(repo_name, slug)` MUST быть закрыты без затрагивания других репозиториев с тем же `slug`. Индексатор MUST NOT отзывать материал или переводить спецификацию в `superseded` из-за блокировки fail-closed сканером секретов, пока файл присутствует в `presentPaths`.

#### Scenario: Отзыв материала и перевод спецификации в superseded при удалении файла из Git
- **GIVEN** Git-источник ранее синхронизировал `openspec/specs/legacy-cap/spec.md` для репозитория `repo-a`, а в другом репозитории `repo-b` существует открытая Action Page `spec_approve` для одноименного `slug="legacy-cap"`
- **WHEN** в новом коммите `repo-a` файл `openspec/specs/legacy-cap/spec.md` удален и выполняется `gitsource.Sync`
- **THEN** материал `repo-a` отзывается с сохранением истории ревизий, спецификация `(repo-a, legacy-cap)` переходит в статус `superseded`, а открытая `spec_approve` Action Page для `repo-a` закрывается
- **AND** спецификация и открытая Action Page для `(repo-b, legacy-cap)` остаются нетронутыми

#### Scenario: Отзыв материала при исключении через `.ctxignore` или `allowlist` с сохранением файла при блокировке секрета
- **GIVEN** ранее синхронизированные файлы `docs/guide.md`, `openspec/specs/ignored-cap/spec.md` и `openspec/specs/secret-cap/spec.md` все еще присутствуют в дереве целевого коммита Git
- **WHEN** `docs/guide.md` исключается из `allowlist`, `openspec/specs/ignored-cap/spec.md` попадает под закоммиченное правило `.ctxignore`, а в `openspec/specs/secret-cap/spec.md` появляется секретный токен, и выполняется `gitsource.Sync`
- **THEN** `docs/guide.md` и `openspec/specs/ignored-cap/spec.md` не попадают в `presentPaths` и отзываются (`RevokedMaterials == 2`), а спецификация `ignored-cap` переводится в статус `superseded`
- **AND** `openspec/specs/secret-cap/spec.md` остается в `presentPaths`, не отзывается, а в `audit_events` фиксируется fail-closed отказ `source.ingest` с `decision="deny"`

## ADDED Requirements

### Requirement: Fail-Closed Secret Scanning and PII Redaction for Connector Titles
`confluence.Sync` (`internal/sources/confluence/client.go`) and `jobs.RunConnectorTriggerIngest` (`internal/jobs/connectors_worker.go`) MUST pass item titles (`p.Title` and `it.title`) through `scanner.SanitizeForIngestion` and `security.RedactPII` prior to persistence or publication. If a secret is detected in a title, ingestion MUST fail closed by incrementing the blocked-secret counter, recording a `decision="deny"` `AuditEvent` with only the `RuleID` and safe path/key (never the raw title), and skipping persistence/publication. When no secret is found, only the PII-redacted title SHALL be stored in materials, proposals, events, directory overviews, and OpenViking publication batches.

#### Scenario: Confluence page title PII is redacted and secret in title is blocked fail-closed
- **GIVEN** Confluence DC returns one page whose title contains a personal email address and a Russian phone number, and a second page whose title contains a private key or bearer credential
- **WHEN** `confluence.Sync` executes with an active `security.Scanner`
- **THEN** the first page is stored and published with `[REDACTED:EMAIL]` and `[REDACTED:PHONE]` in `Material.Title`, `EventSummary`, `DirectoryEntry.Title`, and `BatchResource.Title` (without raw PII)
- **AND** the second page is blocked fail-closed with `BlockedSecret == 1`, a `deny` audit event, and zero persisted material or OpenViking write

#### Scenario: Connector trigger ingest redacts PII and blocks secrets in proposal titles
- **GIVEN** `RunConnectorTriggerIngest` receives one item with an email address in `it.title` and one item with a secret token in `it.title` (and clean markdown bodies)
- **WHEN** `RunConnectorTriggerIngest` processes both items
- **THEN** the first item creates a proposal whose title contains `[REDACTED:EMAIL]` and no raw email
- **AND** the second item is blocked fail-closed (`BlockedSecrets == 1`), emits a `connector.ingest` `deny` audit event, and does not create a proposal

### Requirement: Unique Job Deduplication for Scheduled `SyncAllArgs`
`jobs.SyncAllArgs` (`internal/jobs/sync_worker.go`) SHALL implement `InsertOpts() river.InsertOpts` with `UniqueOpts` (`ByPeriod > 0`) and bounded `MaxAttempts`, ensuring concurrent or multi-replica scheduled `source_sync_all` enqueues collapse cleanly in River.

#### Scenario: `SyncAllArgs` defines River uniqueness window
- **GIVEN** `jobs.SyncAllArgs{}`
- **WHEN** `InsertOpts()` is called on `SyncAllArgs`
- **THEN** the returned `river.InsertOpts` specifies `UniqueOpts.ByPeriod > 0` and `MaxAttempts > 0`

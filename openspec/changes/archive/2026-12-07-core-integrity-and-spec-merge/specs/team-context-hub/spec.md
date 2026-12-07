# Capability: team-context-hub

## ADDED Requirements

### Requirement: Recovery Lease Secrets MUST Be Hashed and Handoff Pin MUST Persist
Система MUST НЕ хранить открытые секреты в `recovery_leases.page_secret_hash` и MUST сохранять состояние `handoff_pinned` в БД на время передачи воспроизведения SSE.

#### Scenario: Recovery page token derives from lease token and hashed secret
- **GIVEN** клиент создает снимок восстановления `CreateRecoverySnapshot`
- **WHEN** запись сохраняется в `recovery_leases`
- **THEN** в `page_secret_hash` сохраняется только SHA-256 хеш (64 hex-символа), `page_token` валидируется только с исходным `lease_token`, а активный `ValidateRecoveryHandoff` выставляет `handoff_pinned = TRUE` до освобождения последнего пина

### Requirement: Fail-Closed Secret Scanning Across MCP and Republish Paths
Все пути записи и повторной публикации контента в `control-plane` (включая MCP `sdd_propose_note` и `POST /api/v1/sources/sync {republish_openviking: true}`) MUST выполнять fail-closed сканирование секретов и PII в заголовках и теле документа.

#### Scenario: MCP proposal rejects secret in title, masks PII, and fails closed on nil scanner
- **GIVEN** клиент вызывает MCP-инструмент `sdd_propose_note`
- **WHEN** заголовок `title` содержит секрет либо сканер недоступен (`nil`)
- **THEN** запрос отклоняется fail-closed без создания записи в `proposals`, а PII в чистом `title` маскируется перед сохранением

#### Scenario: Republish OpenViking and reconciler scan titles and bodies fail-closed and skip revoked materials
- **GIVEN** клиент вызывает `POST /api/v1/sources/sync` с `republish_openviking: true` или запускается реконсилятор
- **WHEN** сканер недоступен, материал отозван (`revoked`) или заголовок/тело содержит секрет
- **THEN** материал НЕ отправляется в `OV.PutResource`, а `republish_openviking` возвращает `503` или `422` без утечки секрета

### Requirement: Approved Proposals MUST Publish Through Authoritative URI Ownership
Утверждение командного предложения (`POST /api/v1/proposals/{id}/approve`) MUST фиксировать опубликованный командный материал через `CommitSourceVersion` (`uri_ownership` и `publication_intents`), чтобы периодический реконсилятор `ReconcileAuthoritativeProjections` поддерживал сходимость командных решений в OpenViking, при сохранении необратимости начатого подтверждения (`publishing` не допускает отклонения и не попадает в поиск до успешной записи в OpenViking).

#### Scenario: Proposal approval registers URI ownership for reconciliation
- **GIVEN** администратор утверждает `pending`-предложение через `POST /api/v1/proposals/{id}/approve`
- **WHEN** `OV.PutResource` завершается успешно
- **THEN** материал фиксируется через `CommitSourceVersion` с записью в `uri_ownership` и `publication_intents` (`confirmed`), и последующий `ReconcileAuthoritativeProjections` восстанавливает его в OpenViking при дрейфе проекции

### Requirement: UpsertSpec MUST Reset Approved Status When Content Changes
При обновлении существующей спецификации через `UpsertSpec` с изменившимся `current_sha256` система MUST сбрасывать `status` из `approved` в `draft` единообразно с `CommitSourceVersion`.

#### Scenario: Spec content change invalidates prior approval
- **GIVEN** спецификация `demo` имеет статус `approved` и `current_sha256 = sha1`
- **WHEN** вызывается `UpsertSpec` для `demo` с новым `current_sha256 = sha2`
- **THEN** статус спецификации сбрасывается в `draft`

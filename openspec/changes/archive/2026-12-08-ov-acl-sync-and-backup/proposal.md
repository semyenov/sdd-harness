---
wave: 1
depends_on: []
owned_paths:
  - internal/openviking/acl_pack.go
  - internal/openviking/acl_pack_test.go
  - internal/api/openviking_acl_backup.go
  - internal/api/openviking_acl_backup_test.go
  - internal/api/server.go
  - internal/ctxclient/openviking_acl_backup.go
  - cmd/ctx/ov_acl_backup_cmd.go
  - cmd/ctx/main.go
---

# Proposal: Синхронизация `/team` -> OpenViking ACL и операторские бэкапы `.ovpack`

## Why

Сейчас `control-plane` управляет жизненным циклом участников `/team` (создание, смена роли, отзыв доступа) и передает `X-OpenViking-User`/`Role` при чтении, но не синхронизирует акторов и ACL в самом OpenViking. Кроме того, отсутствует штатный механизм бэкапа и восстановления `viking://resources/` в `.ovpack` вместе с эмбеддингами. Официальный Go SDK (`v0.0.7`) предоставляет `AdminRegisterUser`, `AdminSetRole`, `AdminRemoveUser`, `ACL`, `GrantACL`, `RevokeACL`, `BackupOVPack` и `RestoreOVPack`.

## What Changes

1. **Адаптер `internal/openviking/acl_pack.go`:**
   - Опциональные интерфейсы `ACLAdmin` (`SyncActor`, `GetACL`, `GrantACL`, `RevokeACL`) и `PackManager` (`BackupOVPack`, `RestoreOVPack`) поверх официального Go SDK.
   - Строгая валидация: URI ACL строго под `viking://resources`; уровни ACL только `read`/`write`/`manage`; роли только `admin`/`user`; пути `.ovpack` — только безопасное имя файла `*.ovpack` внутри выделенного каталога бэкапов без `..`, слешей и управляющих символов.
2. **HTTP API `internal/api/openviking_acl_backup.go` (подключение в `internal/api/server.go`):**
   - Read-only `GET /api/v1/openviking/acl?uri=viking://resources` для аутентифицированных активных акторов.
   - Human admin-only (`requireAdminHumanActor`, запрет `agent` executor) мутирующие эндпоинты под `WithSystemPublisher(ctx)` с записью `audit_events` (`audience=team`):
     - `POST /api/v1/openviking/acl/sync-actors` — синхронизация активных/деактивированных акторов из `store.Repository` в OpenViking;
     - `POST /api/v1/openviking/acl/grant` и `POST /api/v1/openviking/acl/revoke` — управление правами на поддерево `viking://resources/...`;
     - `POST /api/v1/openviking/backup` и `POST /api/v1/openviking/restore` — создание и восстановление `.ovpack` в безопасном каталоге.
3. **Клиент и операторский CLI (`internal/ctxclient/openviking_acl_backup.go`, `cmd/ctx/ov_acl_backup_cmd.go`, `cmd/ctx/main.go`):**
   - Методы клиента и операторские команды `ctx ov-admin acl-sync|acl-get|acl-grant|acl-revoke|backup|restore` (строго вне `AgentCmd`).

## Boundaries & Constraints

- **Always:**
  - Все мутирующие операции ACL/Backup/Restore доступны **только человеку с ролью `admin`** (`requireAdminHumanActor` -> `403` для `member`/`viewer` и для `X-SDD-Executor-Kind: agent`).
  - Все URI строго под `viking://resources`; все имена файлов бэкапов — строго `^[a-zA-Z0-9._-]+\.ovpack$` без path traversal.
  - Никогда не логировать API-ключи, токены акторов или сырые секреты в ответах и `audit_events`.
- **Ask First:**
  - Автоматический вызов `RestoreOVPack` без явного действия оператора.
- **Never:**
  - Не добавлять мутирующие ACL/Backup/Restore команды в `ctx agent ...`.
  - Не принимать произвольные абсолютные пути хоста в `POST /api/v1/openviking/backup|restore`.

## Non-Goals

- Автоматический периодический cron-бэкап в River (можно добавить позже поверх этого API).

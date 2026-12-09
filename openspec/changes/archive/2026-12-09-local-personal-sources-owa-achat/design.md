# Design: Локальные личные источники данных OWA и А-Чат

## Architecture & Decisions

### 1. Границы C4 (`openspec/architecture.yaml`)
- Новые пакеты `internal/sources/localstore`, `internal/sources/owa`, `internal/sources/achat` автоматически покрываются существующим компонентом `sources` (`internal/sources/...`, `allowed_imports: [contracts, openviking, security, store]`).
- Компоненту `cmd-ctx` разрешается импортировать `sources` и `security`.
- В `c1.external_systems` добавляются `exchange-owa` и `achat-express`.

### 2. Локальное хранилище и безопасность (`internal/sources/localstore/`)
- Структура `Item`:
  - `ID` (`mail:<sha256[:16]>` или `chat:<sha256[:16]>`)
  - `Source` (`owa` | `achat`)
  - `Group` (тема ветки или название чата)
  - `Author`, `Title`, `Body`, `Ref` (папка или тип чата), `Attachments []string`
  - `OccurredAt`, `SavedAt` (`time.Time`, UTC), `Edited bool`, `RedactedSecrets int`
- Перед сохранением каждый элемент проходит через `security.Scanner`:
  - `ScanText`: если найдены секреты, совпадения заменяются на `[REDACTED_SECRET]` (или строка маскируется, `RedactedSecrets > 0`), а сырые секреты не пишутся на диск.
  - `RedactPII`: маскирование PII до записи.
- Файлы пишутся в `<StateDir>/<source>/YYYY-MM.jsonl` с правами `0600` (каталоги `0700`).
- По умолчанию `StateDir` = `~/.local/state/sdd-harness/sources` (переопределяется `SDD_SOURCES_STATE_DIR`).

### 3. OWA-клиент (`internal/sources/owa/`)
- Конфигурация из env (без хардкода личных учетных данных в коде):
  - `OWA_HOST` (по умолчанию `owa.alfabank.ru`)
  - `OWA_IP` (опционально, для `--resolve <host>:443:<ip>`)
  - `OWA_LOGIN` (обязателен для живого запроса, например `moscow\U_...`)
  - `OWA_KEYCHAIN_SERVICE` (по умолчанию `rint-exchange`)
  - `OWA_COOKIES_PATH` (по умолчанию `~/.config/sdd-harness/owa-cookies.txt`, права `0600`)
- Интерфейс `ExecRunner` позволяет в тестах подменять вызовы `curl` и `security`.
- Вызов `curl` строго с явным срезом аргументов: `curl -s --noproxy * --ntlm -K - --connect-timeout 5 --max-time 60 ...`, при этом `user = "<login>:<secret>\n"` передается в `cmd.Stdin`, а переменные `HTTP_PROXY`/`HTTPS_PROXY`/`ALL_PROXY` очищаются из `cmd.Env`.
- При `401` выполняется 1 повторная попытка (особенность балансировщика Exchange NTLM).
- Поддерживаются JSON-запросы `FindFolder`, `FindItem` (папки `inbox`, `sentitems` и опциональные), `GetItem` (текст письма + имена вложений).

### 4. А-Чат CDP-клиент (`internal/sources/achat/`)
- Конфигурация: `ACHAT_PORT` (по умолчанию `9333`), базовый URL `http://127.0.0.1:<port>` (переопределяемый в тестах).
- Минимальный RFC 6455 WebSocket-клиент на Go stdlib (`net.DialTimeout`, `crypto/rand`, `crypto/sha1`, `encoding/base64`, `encoding/binary`) — 0 внешних зависимостей.
- Подключается к первому таргету `type == "page"` из `/json/list`, выполняет `Runtime.evaluate` для поиска Redux store (`FIND_STORE`), списка чатов за период (`CHATS`) и чтения сообщений (`READ`).
- Если `unread > 0` и `MarkRead == false`, чат пропускается с записью в `Skipped []SkippedChat`, чтобы не отмечать его прочитанным.

### 5. CLI `ctx source` (`cmd/ctx/source_cmd.go`)
- `ctx source sync [owa|achat|all] [--since 7d] [--mark-read] [--json]`
- `ctx source search <query> [--source owa|achat|all] [--since 30d] [--limit 20] [--json]`
- `ctx source show <id> [--json]`
- `ctx source attach <id> --task <task-id> [--audience restricted|team]`:
  - Читает элемент из `localstore`, прогоняет fail-closed `security.Scanner.ScanText` (блокирует отправку при обнаружении секрета), маскирует PII и публикует сообщение в тред задачи через `ctxclient` (`POST /api/v1/tasks/{id}/messages` с `audience="restricted"` по умолчанию).

## Verification Strategy

1. Unit-тесты:
   - `internal/sources/localstore/store_test.go`: сохранение `0600`, дедупликация/редакции, поиск, маскирование секретов/PII.
   - `internal/sources/owa/client_test.go`: мок `ExecRunner`, передача кредов через stdin (не в argv), ретрай 401, парсинг `FindItem`/`GetItem`/`X-OWA-CANARY`.
   - `internal/sources/achat/client_test.go`: мок HTTP+WebSocket CDP-сервера, чтение чатов/сообщений, пропуск непрочитанных без `--mark-read`.
   - `cmd/ctx/source_cmd_test.go`: `ctx source search`, `ctx source show`, `ctx source attach` (включая fail-closed блокировку секрета).
2. `go test ./internal/sources/... ./cmd/ctx/...`, `go vet ./...`, `./bin/ctx agent arch check`.

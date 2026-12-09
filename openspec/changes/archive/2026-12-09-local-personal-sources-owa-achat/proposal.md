---
wave: 1
depends_on: []
owned_paths:
  - openspec/architecture.yaml
  - internal/sources/localstore/
  - internal/sources/owa/
  - internal/sources/achat/
  - cmd/ctx/source_cmd.go
  - cmd/ctx/main.go
---
# Proposal: Локальные личные источники данных OWA (почта) и А-Чат (local-personal-sources-owa-achat)

## Why

В предыдущей версии рабочего пространства (`rint-workspace-new`) корпоративная почта (Exchange 2019 OWA) и А-Чат (eXpress) были ключевыми источниками рабочего контекста, но работали через разрозненные скрипты на Python (`tools/mail.py`) и Node.js (`tools/achat.mjs`).
В `sdd-harness` собственные сервисы и CLI пишутся исключительно на чистом Go (`go 1.26+`), а личные переписки разработчика не должны автоматически попадать в общий командный OpenViking.

Нужно перенести оба источника в клиентский бинарник `ctx` на чистом Go с локальным защищенным архивом (`0600`), локальным поиском для человека и агента, и явной контролируемой привязкой выбранного письма/треда к задаче в `ctx-serve`.

## What Changes

1. **Локальный защищенный архив (`internal/sources/localstore/`):**
   - Хранение синхронизированных записей по источникам (`owa`, `achat`) в помесячных JSONL-файлах (`~/.local/state/sdd-harness/sources/<source>/YYYY-MM.jsonl`) с правами `0700`/`0600`.
   - Дедупликация по стабильному `ID`, поддержка обновлений/редакций (`edited: true`), маскирование PII и fail-closed фильтрация секретов через `internal/security` до записи на диск.
   - Полнотекстовый локальный поиск (`Search`) и выборка по ID (`GetByID`).
2. **Read-only клиент Exchange OWA (`internal/sources/owa/`):**
   - Чистый Go поверх нативного `curl --ntlm --noproxy * -K -` через `os/exec` с явными срезами аргументов (учетные данные строго через stdin, без попадания в argv или логи).
   - Чтение пароля из macOS Keychain (`security find-generic-password`), поддержка `OWA_HOST`, `OWA_IP` (`--resolve`), `OWA_LOGIN`, `OWA_KEYCHAIN_SERVICE`, cookie-файла `0600` и заголовка `X-OWA-CANARY`.
   - Операции только на чтение: `Folders`, `Recent`, `Show` (Exchange JSON `FindFolder`, `FindItem`, `GetItem`).
3. **Read-only CDP-клиент А-Чата (`internal/sources/achat/`):**
   - Чистый Go (stdlib HTTP + RFC 6455 WebSocket, без Node.js) к локальному Chromium DevTools Protocol (`http://127.0.0.1:9333/json/list`, порт настраивается `ACHAT_PORT`).
   - Извлечение чатов и расшифрованных сообщений из React/Redux-хранилища открытого приложения А-Чат.
   - По умолчанию пропускает чаты с непрочитанными сообщениями (если не передан `--mark-read`), чтобы не снимать статус непрочитанного.
4. **CLI `ctx source` (`cmd/ctx/source_cmd.go`, `cmd/ctx/main.go`) и C4-архитектура (`openspec/architecture.yaml`):**
   - `ctx source sync [owa|achat|all] [--since 7d] [--mark-read] [--json]`
   - `ctx source search <query> [--source owa|achat|all] [--since 30d] [--limit 20] [--json]`
   - `ctx source show <id> [--json]`
   - `ctx source attach <id> --task <task-id> [--audience restricted|team]` — fail-closed проверка секретов + маскирование PII перед отправкой в `ctx-serve` (по умолчанию `restricted`).
   - Обновление `openspec/architecture.yaml`: добавление `sources` и `security` в `cmd-ctx.allowed_imports` и внешних систем `exchange-owa`, `achat-express` в `c1.external_systems`.

## Impact

- Чистый Go, ноль зависимостей Python/Node.js и ноль новых внешних Go-модулей.
- Личные письма и чаты никогда не покидают локальную машину без явного действия `ctx source attach`.
- Существующие серверные источники (`git`, `confluence`) и API `ctx-serve` не ломаются.

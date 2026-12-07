---
wave: 1
depends_on: []
owned_paths:
  - internal/ctxclient/credentials.go
  - internal/ctxclient/token.go
  - internal/ctxclient/doctor.go
  - internal/ctxclient/auth_doctor_test.go
  - cmd/ctx/auth_doctor.go
  - cmd/ctx/auth_doctor_test.go
---

# Proposal: Прозрачная авторизация (`ctx auth`), диагностика (`ctx doctor`) и Web-first навигация (`ctx open`)

## Problem & Motivation

Недавняя практика использования `ctx` выявила три системных источника трения для оператора и разработчиков:

1. **Слепые ошибки `401 Unauthorized` / `403 Forbidden`:** разработчик не видит, откуда `ctx` взял Bearer-токен (из `--token`, `CONTROL_PLANE_TOKEN`, `AGENT_CONTROL_PLANE_TOKEN` или `deploy/docker/.env`) и какую роль (`admin`, `member`, `viewer`) имеет текущий токен. Например, переменная `CONTROL_PLANE_TOKEN=sdd-admin-change-me` (плейсхолдер) или токен агента с ролью `member` приводят к непонятным `403 admin role required` без диагностики источника.
2. **Нет единой команды диагностики среды (`ctx doctor`):** после слияния волн или обновления репозитория неочевидно, совпадает ли установленный `~/.local/bin/ctx` / запущенный `harnessd` со свежим состоянием кода, доступен ли сокет `harnessd`, какие хуки (`agy`/`codex`/`pigo`) зарегистрированы и не заблокирована ли сессия неразрешенными маркерами `AuditSpool`.
3. **Разрыв между терминалом и чистым Go SSR Web UI:** все ключевые разделы (`/inbox`, `/tasks`, `/specs`, `/proposals`, `/events`) уже реализованы в Web UI, но из терминала нет быстрой команды `ctx open [section]` для перехода к нужному разделу (или вывода URL в headless/SSH окружении).

## Goals

1. Добавить именованные профили аутентификации (`~/.config/sdd-harness/credentials.json` с правами `0600`) и команды `ctx auth login | whoami | switch | logout`:
   - `ctx auth login [--profile default|admin|member] [--url ...] [--token ... | --token-stdin]`: проверяет токен через `GET /api/v1/me` до сохранения, записывает профиль в `credentials.json` (`0600`) и делает его активным.
   - `ctx auth whoami [--dir .] [--json]`: показывает эффективный URL, источник токена (`flag`, `env:CONTROL_PLANE_TOKEN`, `env:AGENT_CONTROL_PLANE_TOKEN`, `profile:<name>`, `dotenv:<path>`, `none`) и фактическую идентичность из `GET /api/v1/me` (`actor_id`, `display_name`, `role`, `executor_kind`) без раскрытия сырого токена.
   - `ctx auth switch <profile>` и `ctx auth logout [--profile <name>]`: переключение и удаление профилей.
2. Расширить `internal/ctxclient/token.go` функцией `ResolveTokenWithSource(baseURL, explicitToken, searchDir string) (token, source string)` с четким приоритетом: `--token` -> `CONTROL_PLANE_TOKEN` -> `AGENT_CONTROL_PLANE_TOKEN` -> активный профиль `credentials.json` (при совпадении нормализованного origin URL) -> loopback-only `deploy/docker/.env`.
3. Добавить команду `ctx doctor [--dir .] [--state-dir /tmp] [--sock ...] [--json]`:
   - проверяет доступность `control-plane` (`/health`),
   - проверяет активный токен, источник токена и роль через `/api/v1/me`,
   - проверяет доступность локального сокета `harnessd` (`IsHarnessDaemonReachable`),
   - сравнивает время модификации/наличие установленного бинарника `ctx` и `harnessd` относительно последнего коммита репозитория (предупреждая о необходимости `make reload-cp && make install-local`),
   - проверяет наличие конфигурации хуков (`agy`, `codex`, `pigo`) в целевом каталоге,
   - проверяет `AuditSpool` на незакрытые маркеры блокировки (`UnresolvedMarkers`) и подсказывает `ctx unlock`.
4. Добавить команду `ctx open [inbox|tasks|specs|proposals|events] [--print-only]` для быстрого открытия нужного раздела Go SSR Web UI в системном браузере (`open` на macOS, `xdg-open` на Linux) или безопасного вывода URL.

## Non-Goals

- Запись секретов или Bearer-токенов в `config.json`, Git, stdout, stderr или `audit_events`.
- Удаление `internal/tui/inlinehelper` в этой волне (вынесено в отдельное решение, чтобы не ломать существующие ожидания до явного подтверждения пользователя).
- Отправка токенов из `deploy/docker/.env` на не-loopback URL (существующий инвариант loopback-only сохраняется).

## Boundaries & Constraints

- **Always:**
  - Файл `credentials.json` MUST создаваться атомарно (temp + `0600` + rename) в каталоге `0700` и никогда не попадать в репозиторий.
  - Профили в `credentials.json` MUST привязываться к нормализованному URL (`scheme://host[:port]`), чтобы токен одного окружения не отправлялся на другой хост.
  - Ни `ctx auth`, ни `ctx doctor` никогда не печатают сырой Bearer-токен (даже при `--json`).
  - `ctx open` MUST валидировать целевой раздел по строгому белому списку (`inbox`, `tasks`, `specs`, `proposals`, `events`) и запускать браузер через `os/exec` с явными аргументами без shell-интерполяции.
- **Ask First:**
  - Полное удаление `internal/tui/inlinehelper` и отключение TTY-меню `ctx`.
- **Never:**
  - Никогда не логировать и не возвращать сырые токены или содержимое `.env`.
  - Никогда не читать `.env` для удаленных (не-loopback) `CONTROL_PLANE_URL`.
  - Никогда не добавлять не-Go зависимости или внешние импорты в `cmd/harness-hook`.

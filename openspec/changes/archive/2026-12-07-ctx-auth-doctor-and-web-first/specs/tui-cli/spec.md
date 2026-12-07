# Capability Delta: tui-cli

## ADDED Requirements

### Requirement: Управление профилями авторизации `ctx auth` и прозрачный источник токена
The `ctx` CLI SHALL provide `ctx auth login`, `ctx auth whoami`, `ctx auth switch`, and `ctx auth logout` backed by an atomic `0600` credentials file (`credentials.json`) storing named origin-scoped profiles without leaking raw tokens to stdout, stderr, or `config.json`. `ctxclient.ResolveTokenWithSource` SHALL resolve tokens in strict precedence order (`--token` > `CONTROL_PLANE_TOKEN` > `AGENT_CONTROL_PLANE_TOKEN` > active profile matching normalized origin URL > loopback-only `deploy/docker/.env`) and return the exact source label alongside the token.

#### Scenario: Вход, переключение профилей и прозрачная диагностика источника в `ctx auth whoami`
- **GIVEN** запущен `control-plane`, различающий токены `admin` и `member` через `GET /api/v1/me`, и изолированный путь `SDD_CREDENTIALS_PATH`
- **WHEN** разработчик выполняет `ctx auth login --profile admin --token <admin_tok>`, `ctx auth login --profile dev --token <member_tok>`, `ctx auth whoami --json` и `ctx auth switch admin`
- **THEN** файл `credentials.json` создается с правами `0600`, `ctx auth whoami` показывает активный источник `profile:dev` (а после `switch` -- `profile:admin`), фактическую роль из `/api/v1/me` и не содержит сырой токен в выводе, а профиль для другого хоста не используется.

### Requirement: Единая диагностика среды командой `ctx doctor`
The `ctx` CLI SHALL provide a read-only `ctx doctor [--dir .] [--state-dir /tmp] [--sock ...] [--json]` command that verifies `control-plane` reachability (`/health`), active token source and role (`/api/v1/me`), `harnessd` Unix socket reachability, binary freshness relative to the latest repository commit (`git log -1`), local agent hook configuration (`agy`, `codex`, `pigo`), and unresolved `AuditSpool` markers without mutating repository state or printing secrets.

#### Scenario: `ctx doctor` выявляет рабочую среду и неразрешенный маркер аудита без утечки секретов
- **GIVEN** доступный тестовый `control-plane`, временный `AuditSpool` с неразрешенным маркером и тестовый worktree с `.agents/hooks.json`
- **WHEN** разработчик запускает `ctx doctor --dir <wt> --state-dir <state> --json`
- **THEN** команда возвращает структурированный JSON со статусами `control_plane=ok`, `auth=ok` (с ролью и источником токена без сырого токена), `hooks=ok`, `audit_spool=fail` с подсказкой `ctx unlock`.

### Requirement: Web-first переход к разделам Go SSR командой `ctx open`
The `ctx` CLI SHALL provide `ctx open [inbox|tasks|specs|proposals|events] [--print-only]` that resolves the target section strictly from an allowlist against the effective `control-plane` URL, prints the URL, and opens the system browser via `os/exec` without shell interpolation unless `--print-only` is set.

#### Scenario: `ctx open` формирует корректные URL разрешенных разделов и отклоняет неизвестный раздел
- **GIVEN** `CONTROL_PLANE_URL=http://127.0.0.1:8799`
- **WHEN** разработчик запускает `ctx open proposals --print-only` и `ctx open unknown --print-only`
- **THEN** первая команда печатает `http://127.0.0.1:8799/proposals` и завершается с кодом `0`, а вторая отклоняется с понятным списком допустимых разделов.

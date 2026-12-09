# Design: Единый ~/.ctx, многослойный config.yaml и унификация имен/скилла на ctx

## 1. Структура каталога `~/.ctx/`

```text
~/.ctx/                         # CTX_HOME (0700)
├── config.yaml                 # единый конфиг (koanf/v2, 0600, без секретов)
├── credentials.json            # токены профилей (0600, отдельно от config.yaml)
├── daemon.sock                 # Unix-сокет (0600; fallback /tmp/ctx-<uid>.sock если len > 100)
├── daemon.log                  # ротируемый JSON slog-лог (lumberjack.v2)
├── owa-cookies.txt             # эфемерные cookies OWA (0600)
├── state/                      # постоянное состояние демона (0700)
│   ├── audit_spool/            # producer_id, markers/, events/, reconciled/
│   ├── sse_cursor.json         # курсор SSE recovery.v1
│   ├── recovery_snapshot.json  # снимок recovery
│   └── last_seq                # legacy fallback
└── sources/                    # локальный приватный архив OWA / A-Chat (0700)
```

Внутри каждого репозитория/worktree сохраняется проектный `<repo>/.ctx/` (`session.json`, `brief.md`, `materials/`, `review-snapshot.json`, `admission.json`, опциональный `<repo>/.ctx/config.yaml`).

## 2. Leaf-пакет `internal/ctxpaths` (`stdlib_only: true`)

Выделяется отдельный leaf-пакет без сторонних зависимостей, чтобы его мог безопасно импортировать fast-path `ctx hook` (`<25 ms`) и все клиентские/демонные пакеты:
- `HomeDir() (string, error)`: `CTX_HOME` -> `~/.ctx`.
- `ConfigPath() (string, error)` / `LegacyConfigPath() (string, error)`: `SDD_CONFIG_PATH` -> `<HomeDir>/config.yaml` (read-fallback `<XDG_CONFIG_HOME или ~/.config>/sdd-harness/config.json`).
- `CredentialsPath() (string, error)` / `LegacyCredentialsPath() (string, error)`: `SDD_CREDENTIALS_PATH` -> `<HomeDir>/credentials.json` (read-fallback `<XDG_CONFIG_HOME или ~/.config>/sdd-harness/credentials.json`).
- `StateDir() string`: `SDD_HARNESS_STATE_DIR` -> `/run/harness` (если существует `/run/harness/harnessd.sock`) -> `<HomeDir>/state`.
- `DaemonSocketPath() string` / `DialSocketPath() string`: `SDD_HARNESS_SOCK` -> `/run/harness/harnessd.sock` (если существует) -> `<HomeDir>/daemon.sock` (при `len <= 100`, иначе `/tmp/ctx-<uid>.sock`). `DialSocketPath()` при отсутствии целевого сокета и неустановленном `SDD_HARNESS_SOCK` проверяет legacy `/tmp/sdd-harnessd.sock`.
- `DaemonLogPath() string`: `<HomeDir>/daemon.log`.
- `SourcesDir() string` / `LegacySourcesDir() string`: `SDD_SOURCES_STATE_DIR` -> `<HomeDir>/sources` (read-fallback `~/.local/state/sdd-harness/sources`).
- `OWACookiesPath() string`: `OWA_COOKIES_PATH` -> `<HomeDir>/owa-cookies.txt`.

## 3. Единый конфиг `koanf/v2`, `renameio/v2` и `lumberjack.v2`

- `UserConfig` загружается через `koanf.New(".")` + `file.Provider` + `yaml.Parser()` (и `json.Parser()` для `.json`/legacy) + опциональный `<repo>/.ctx/config.yaml` + env (`CTX_URL`/`CONTROL_PLANE_URL`, `SDD_*`) + CLI flags.
- Запись `config.yaml`, `credentials.json` и `sse_cursor.json` выполняется атомарно через `renameio.WriteFile(..., 0o600)` в каталог `0700` (с предварительной проверкой симлинков `os.Lstat`).
- `ctx daemon run` объединяет `UserConfig` с env и пишет JSON `slog` через `lumberjack.Logger` в `~/.ctx/daemon.log` (`MaxSize: 20`, `MaxBackups: 3`, `MaxAge: 14`, `Compress: true`).

## 4. Унификация скилла и имен локальной обвязки на `ctx`

- **Один скилл `.agents/skills/ctx/` (`name: ctx`):** `embed_skills.go` встраивает `.agents/skills/ctx/*.md`; `InstallEmbeddedSkills` ставит в `~/.gemini/config/skills/ctx`, `~/.codex/skills/ctx`, `~/.pi-go/skills/ctx` и удаляет устаревший `skills/sdd-harness`. Лишние `.agents/skills/openspec-workflow/` и `.agents/skills/sdd-verify/` удаляются, а 3 уникальных правила верификации переносятся в `AGENTS.md`.
- **Правило №6 в `SKILL.md`:** блок действий пользователя (ссылки `/p/{id}`/`/r/{id}`, команды для терминала и редактора, варианты `[A]`/`[B]`/`[C]`) всегда выводится в самом низу ответа.
- **Сервис и клиентские конфиги:** LaunchAgent label `io.ctx.daemon` (`~/Library/LaunchAgents/io.ctx.daemon.plist` с bootout legacy `io.sdd-harness.harnessd` и `io.sdd-harness.ctx-daemon`), правила Codex `ctx.rules` (с очисткой `sdd-harness.rules`), MCP-сервер `ctx` (в `mcp_config.json` и `[mcp_servers.ctx]` в `config.toml` с миграцией/удалением старого ключа `sdd-control-plane`).
- В `openspec/architecture.yaml`: компонент `ctxpaths` (`packages: [internal/ctxpaths]`, `stdlib_only: true`) разрешен в `sources`, `harness`, `ctxclient`, `tui`, `cmd-ctx`.

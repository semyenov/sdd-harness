# Capability: ctx-cli-and-home

## ADDED Requirements

### Requirement: Безопасный старт фичи с canonical_capabilities и откатом ветки при ошибке

Функция `StartFeature` (`internal/ctxclient/workflow.go`, команды `ctx start` и `ctx agent start`) MUST передавать пустую строку `""` в качестве `rawCapability` при вызове `ScaffoldOpenSpecChange`, позволяя детерминированному резолверу выбрать существующую возможность или каноническую возможность из `openspec/config.yaml` (`canonical_capabilities`) вместо принудительного использования сырого slug изменения. При любой ошибке создания каркаса OpenSpec или записи wave frontmatter после `PrepareWorktree`, `StartFeature` MUST откатывать не только рабочий каталог worktree (`RemoveWorktree`), но и созданную локальную ветку `feat/<slug>` через нативный вызов `git branch -D`.

#### Scenario: StartFeature создает валидный каркас при заданных canonical_capabilities
- **GIVEN** git-репозиторий с `openspec/config.yaml`, в котором задан список `canonical_capabilities: [ctx-cli-and-home, openspec-governance]`, и отсутствует каталог `openspec/specs/my-new-feature`
- **WHEN** вызывается `StartFeature` с `Name: "my-new-feature"`
- **THEN** `ScaffoldOpenSpecChange` получает пустую `rawCapability`, создает дельту внутри канонической возможности из `canonical_capabilities` и `StartFeature` завершается без ошибки валидации OpenSpec

#### Scenario: Откат StartFeature удаляет worktree и ветку feat/<slug> при ошибке каркаса
- **GIVEN** git-репозиторий, в котором уже существует каталог `openspec/changes/dup-slug` (или запись frontmatter завершается ошибкой)
- **WHEN** вызывается `StartFeature` с `Name: "dup-slug"`
- **THEN** `StartFeature` возвращает ошибку, созданный worktree удален с диска и локальная ветка `feat/dup-slug` отсутствует в `git branch --list`

### Requirement: Рекурсивное встраивание, хэширование и установка каталога навыка ctx

Пакет `embed_skills.go` MUST встраивать через `//go:embed` не только корневые Markdown-файлы `.agents/skills/ctx/*.md`, но и справочные файлы подкаталога `.agents/skills/ctx/references/*.md` (включая `references/cli-and-ops.md`). Функция `EmbeddedSkillSHA256` MUST вычислять детерминированный SHA-256 рекурсивно по всем встроенным файлам в отсортированном порядке POSIX-путей, а `InstallEmbeddedSkills` (`internal/ctxclient/setup.go`) MUST рекурсивно создавать подкаталоги и распаковывать все встроенные файлы (включая `references/cli-and-ops.md`) в целевые каталоги `agy`, `codex` и `pi-go`, сохраняя существующие dev-симлинки без флага `--force`.

#### Scenario: EmbeddedSkillFS и EmbeddedSkillSHA256 рекурсивно включают references/cli-and-ops.md
- **GIVEN** встроенная файловая система `sddharness.EmbeddedSkillFS()`
- **WHEN** читается файл `references/cli-and-ops.md` и вычисляется `sddharness.EmbeddedSkillSHA256()`
- **THEN** файл `references/cli-and-ops.md` доступен и непуст, а `EmbeddedSkillSHA256()` возвращает детерминированный 64-символьный hex-дайджест, учитывающий файлы в подкаталогах

#### Scenario: InstallEmbeddedSkills рекурсивно распаковывает references/cli-and-ops.md и сохраняет dev-симлинки
- **GIVEN** изолированный `HOME` с dev-симлинком в `~/.codex/skills/ctx` и обычными каталогами для `agy` и `pi-go`
- **WHEN** выполняется `InstallEmbeddedSkills(homeDir, false)`
- **THEN** в `~/.gemini/config/skills/ctx/references/cli-and-ops.md` и `~/.pi-go/skills/ctx/references/cli-and-ops.md` записан актуальный справочник, записаны файлы `.sdd-skill-sha256`, а dev-симлинк `~/.codex/skills/ctx` остается нетронутым

### Requirement: Актуальная классификация целей и чистый JSON-вывод в ctx apply

Функция `PlanApplyActions` (`cmd/ctx/apply_cmd.go`) MUST сопоставлять изменения в `cmd/ctx-serve/` (вместо устаревшего `cmd/control-plane/`), `internal/mcp/`, `internal/security/`, `internal/service/`, `internal/web/` и `internal/openspec/` с целью `reload-cp`, а изменения в `embed_skills.go`, `.agents/skills/ctx/` и `internal/security/` с целью `install-local`. При запуске `ctx apply --json` (без `--dry-run`) команда MUST NOT выводить человекочитаемый план и stdout дочерних процессов `make` в `cli.stdout()`; вывод `make` MUST перенаправляться в `cli.stderr()`, а `cli.stdout()` MUST содержать исключительно валидный JSON-объект результата.

#### Scenario: PlanApplyActions классифицирует cmd/ctx-serve, пакеты control-plane и встроенный навык
- **GIVEN** списки измененных файлов по отдельности для `cmd/ctx-serve/main.go`, `internal/mcp/server.go`, `internal/service/proposals.go`, `internal/web/render.go`, `internal/openspec/openspec.go`, `internal/security/scanner.go`, `embed_skills.go` и `.agents/skills/ctx/references/cli-and-ops.md`
- **WHEN** для каждого пути вызывается `PlanApplyActions([]string{path}, false)`
- **THEN** пути `cmd/ctx-serve/`, `internal/mcp/`, `internal/service/`, `internal/web/`, `internal/openspec/` и `internal/security/` устанавливают `NeedReloadCP=true`, а пути `embed_skills.go`, `.agents/skills/ctx/...` и `internal/security/` устанавливают `NeedInstallLocal=true`

#### Scenario: ctx apply --json выводит в stdout только валидный JSON при выполнении make
- **GIVEN** изолированный git-репозиторий с тестовым `Makefile`, в котором цель `install-local` печатает диагностическую строку в stdout, и измененным файлом `embed_skills.go`
- **WHEN** выполняется `ctx apply --dir <repo> --force --json`
- **THEN** `cli.stdout()` полностью разбирается через `json.Unmarshal` со статусом `"applied"` и `executed: ["install-local"]`, а текстовый вывод `make` попадает в `cli.stderr()` и отсутствует в `cli.stdout()`

### Requirement: Поддержка Windows-артефактов .exe и эффективного URL в ctx upgrade

Функция `UpgradeBinary` (`internal/ctxclient/upgrade.go`) MUST формировать имя платформенного артефакта `ctx-windows-<arch>.exe` при `GOOS == "windows"` и `ctx-<os>-<arch>` на остальных платформах, сохраняя fail-closed сверку SHA-256 по `checksums.txt`. Команда `UpgradeCmd.Run` (`cmd/ctx/upgrade_cmd.go`) MUST определять базовый URL сервера через `cli.effectiveURL()`, соблюдая приоритет флага `--url`, переменной окружения `CONTROL_PLANE_URL`, активного профиля и `config.yaml`.

#### Scenario: UpgradeBinary скачивает и проверяет артефакт с расширением .exe для windows
- **GIVEN** тестовый HTTP-сервер релизов с `checksums.txt` и бинарником `ctx-windows-amd64.exe`
- **WHEN** вызывается `UpgradeBinary` с `GOOS: "windows"`, `GOARCH: "amd64"` и `ReleaseURL`
- **THEN** запрашивается артефакт `ctx-windows-amd64.exe`, сверяется его SHA-256 и в `UpgradeResult.AssetName` возвращается `"ctx-windows-amd64.exe"`

#### Scenario: ctx upgrade использует cli.effectiveURL() с приоритетом --url и активного профиля
- **GIVEN** герметичный `CTX_HOME` с другим URL в `config.yaml` и локальный тестовый сервер релизов, переданный через `--url` (или активный профиль `credentials.json`)
- **WHEN** выполняется `ctx upgrade --url <test-server> --json`
- **THEN** запрос `/api/v1/version` и `/downloads/checksums.txt` отправляется на `<test-server>`, определенный через `cli.effectiveURL()`

### Requirement: Корректное определение корня репозитория и измененных файлов в ctx agent close

Команда `AgentCloseCmd.Run` (`cmd/ctx/agent_close.go`) MUST определять корень git-репозитория через `git -C <repo> rev-parse --show-toplevel` до поиска и архивации `openspec/changes/<change>`, чтобы вызов `ctx agent close --change <slug>` корректно работал из любого подкаталога репозитория. Функция `collectGitCommitReport` MUST вызывать `git diff-tree --no-commit-id --name-only -r -m --first-parent --root <sha>` для полного извлечения списка измененных файлов как для обычных коммитов, так и для root-коммита и merge-коммита.

#### Scenario: ctx agent close --change находит и архивирует изменение при запуске из подкаталога
- **GIVEN** git-репозиторий с валидным активным изменением `openspec/changes/demo-change/` и подкаталогом `sub/dir`
- **WHEN** выполняется `ctx agent close --task <id> --summary "Done" --repo <repo>/sub/dir --change demo-change`
- **THEN** корень репозитория определяется через `git rev-parse --show-toplevel`, изменение `demo-change` архивируется в `openspec/changes/archive/` и задача закрывается в CTX Hub

#### Scenario: collectGitCommitReport извлекает список файлов для root-коммита и merge-коммита
- **GIVEN** временный git-репозиторий, содержащий начальный root-коммит с файлом `init.txt` и последующий merge-коммит (`--no-ff`), добавляющий `feature.go`
- **WHEN** вызывается `collectGitCommitReport` для SHA root-коммита и для SHA merge-коммита
- **THEN** для root-коммита возвращается `["init.txt"]`, а для merge-коммита возвращается `["feature.go"]`

### Requirement: Приоритетное разрешение session_id при синхронизации lease worktree

Функция `SyncWorktreeLeaseState` (`internal/ctxclient/lease_sync.go`) MUST определять локальный `session_id` агента (с санитизацией через `contracts.SanitizeAgentSession`) в строгом порядке приоритета: `SDD_SESSION_ID` -> `AGY_CONVERSATION_ID` -> `CODEX_SESSION_ID` -> `PI_SESSION_ID` -> `binding.AgentConversationID` (из `.ctx/session.json`), вместо чтения несуществующей переменной `SDD_AGENT_SESSION_ID`, сохраняя последующее переиспользование `session_id` существующего активного lease на сервере и fallback `ctx-cli-<worktree>`.

#### Scenario: SyncWorktreeLeaseState выбирает session_id по приоритету переменных окружения и session.json
- **GIVEN** worktree с `.ctx/session.json`, содержащим `agent_conversation_id: "conv-from-binding"`, и тестовый HTTP-сервер CTX Hub без активного lease для этого worktree
- **WHEN** `SyncWorktreeLeaseState` вызывается сначала при пустых переменных окружения, затем с `AGY_CONVERSATION_ID="agy-42"`, а затем с `SDD_SESSION_ID="sdd-99"` и `AGY_CONVERSATION_ID="agy-42"`
- **THEN** в payload `POST /api/v1/leases/heartbeat` передается `"conv-from-binding"`, затем `"agy-42"`, и затем `"sdd-99"` соответственно

### Requirement: Релизная готовность и переносимость Docker-манифестов локального и быстрого контуров

Файлы развертывания в `deploy/docker/` MUST соответствовать инвариантам стека и не содержать конфликтующих сетевых алиасов или персональных путей хоста:
- `deploy/docker/docker-compose.local.yml` MUST использовать образ `postgres:17-alpine` с томом `/var/lib/postgresql/data` и MUST NOT назначать сервису `postgres` сетевые алиасы `sdd-control-plane` или `control-plane`.
- `deploy/docker/Dockerfile.control-plane.local` MUST устанавливать пакеты `git`, `ca-certificates` и `postgresql17-client`.
- `deploy/docker/Dockerfile.control-plane.fast` MUST устанавливать `postgresql17-client` и создавать каталог `/var/lib/sdd/backups` с владельцем `sdd:sdd`.
- `deploy/docker/Dockerfile.control-plane` MUST объявлять `ARG VERSION=dev` и передавать `-ldflags="-s -w -X main.Version=${VERSION}"` в команду `go build`.
- `deploy/docker/docker-compose.fast.yml` MUST NOT содержать активные личные host-маунты (`../../../ri-adapter-bki-formats`, `../../../rint-docs`, `../../../analytics`) в секции `volumes` (допускается только закомментированный пример) и MUST указывать `.runtime/linux-bin/ctx-serve` в заголовке комментария.

#### Scenario: docker-compose.local.yml использует postgres:17-alpine без конфликтующих алиасов на postgres
- **GIVEN** файл `deploy/docker/docker-compose.local.yml`
- **WHEN** проверяется конфигурация сервисов `postgres` и `ctx-serve`
- **THEN** сервис `postgres` использует `postgres:17-alpine` с томом `/var/lib/postgresql/data` и подключен к `sdd-net` без алиасов `sdd-control-plane` и `control-plane`, которые остаются только на `ctx-serve`

#### Scenario: Dockerfile-образы control-plane устанавливают зависимости, каталог бэкапов и версию
- **GIVEN** файлы `deploy/docker/Dockerfile.control-plane`, `deploy/docker/Dockerfile.control-plane.fast` и `deploy/docker/Dockerfile.control-plane.local`
- **WHEN** инспектируются инструкции сборки этих образов
- **THEN** `Dockerfile.control-plane` содержит `ARG VERSION=dev` и `-X main.Version=${VERSION}`, `Dockerfile.control-plane.fast` устанавливает `postgresql17-client` и создает `/var/lib/sdd/backups` с `chown sdd:sdd`, а `Dockerfile.control-plane.local` устанавливает `git`, `ca-certificates` и `postgresql17-client`

#### Scenario: docker-compose.fast.yml переносим и не содержит активных личных host-маунтов
- **GIVEN** файл `deploy/docker/docker-compose.fast.yml`
- **WHEN** разбирается YAML-структура сервиса `ctx-serve` и его шапка
- **THEN** активные `volumes` сервиса `ctx-serve` не содержат путей `../../../ri-adapter-bki-formats`, `../../../rint-docs` или `../../../analytics`, а заголовочный комментарий ссылается на `.runtime/linux-bin/ctx-serve`

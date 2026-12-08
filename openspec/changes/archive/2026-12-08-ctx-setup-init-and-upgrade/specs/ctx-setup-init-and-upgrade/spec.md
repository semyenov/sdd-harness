# Capability: ctx-setup-init-and-upgrade

## ADDED Requirements

### Requirement: Автономная установка skills, правил и сервиса демона через `ctx setup`
When разработчик выполняет `ctx setup` на macOS или Linux, `ctx` SHALL распаковать встроенный навык `sdd-harness` из `embed_skills.go`, записать правила Codex и сгенерировать сервис автозапуска `ctx daemon run` (LaunchAgent или systemd user unit) без хранения токенов в файле сервиса.

#### Scenario: `SetupWorkstation` устанавливает skills и сервис без захардкоженных токенов
- **GIVEN** пустой временный `HOME` и `ctxBin = "/usr/local/bin/ctx"`
- **WHEN** вызывается `SetupWorkstation` для `darwin` и `linux`
- **THEN** создаются `SKILL.md` в каталогах `agy`/`codex`/`pi-go`, `sdd-harness.rules` и файл сервиса (`plist` / `.service`) с командой `daemon run` и без секретов

### Requirement: Переносимые хуки репозитория через `ctx init` и безопасное самообновление `ctx upgrade`
When разработчик выполняет `ctx init` в репозитории, `ctx` SHALL создавать `.agents/hooks.json` и `.codex/hooks.json` с переносимой командой `ctx hook` без абсолютных путей домашнего каталога; when выполняется `ctx upgrade`, клиент SHALL сверять SHA-256 по `checksums.txt` в режиме fail-closed до замены бинарника.

#### Scenario: `InitRepoHooks` пишет переносимый `hooks.json`, а `UpgradeBinary` отклоняет битый SHA-256
- **GIVEN** временный репозиторий и тестовый HTTP-сервер релизов с `checksums.txt`
- **WHEN** вызывается `InitRepoHooks` и `UpgradeBinary` (с валидным и подмененным хэшем)
- **THEN** `.agents/hooks.json` содержит `ctx hook --agent=agy` без `/Users/`, валидный upgrade атомарно заменяет бинарник, а несовпадение SHA-256 оставляет старый бинарник нетронутым

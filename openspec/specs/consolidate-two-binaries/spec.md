# Capability: consolidate-two-binaries

## Requirements

### Requirement: Единый клиентский бинарник `ctx` с fast-path `ctx hook`, `ctx daemon` и обратной совместимостью `argv[0]`
When запускается `ctx hook` или бинарник вызывается через симлинк `harness-hook` / `harnessd`, `cmd/ctx` SHALL выполнять диспетчеризацию до инициализации CLI-парсера Kong и поддерживать полный протокол адаптеров (`agy`, `codex`, `pigo`) и локального демона `harness.Daemon`.

#### Scenario: `ctx hook` и `argv[0]=harness-hook` возвращают нативный ответ протокола
- **GIVEN** payload хука `agy` / `codex` / `pigo`
- **WHEN** вызывается `runHookArgs` через `ctx hook` или через `argv[0] == "harness-hook"`
- **THEN** выполняется парсинг адаптера и обращение к Unix-сокету демона (с fail-closed на `pre_tool`/`before_turn` при недоступности сокета)

### Requirement: Серверный бинарник `ctx-serve` с раздачей `/api/v1/version`, `/install.sh` и `/downloads/{file}`
When `ctx-serve` запущен с настроенным `CTX_DOWNLOADS_DIR`, сервер SHALL отдавать `GET /api/v1/version`, `GET /install.sh` и `GET /downloads/{file}` строго для разрешенных имен файлов без path traversal.

#### Scenario: Запрос `/install.sh`, `/api/v1/version` и `/downloads/ctx-darwin-arm64` проходит, а path traversal отклоняется
- **GIVEN** `CTX_DOWNLOADS_DIR` с файлами `ctx-darwin-arm64` и `checksums.txt`
- **WHEN** запрашиваются `/api/v1/version`, `/install.sh`, `/downloads/ctx-darwin-arm64` и `/downloads/../secret`
- **THEN** валидные запросы возвращают 200 OK с корректным содержимым, а path traversal возвращает 400/404

### Requirement: Раздача релизных артефактов dist/latest из Docker CTX Hub
Цель `make release` MUST копировать собранные бинарники и `checksums.txt` в стабильный каталог `dist/latest/`, а `deploy/docker/docker-compose.yml` MUST монтировать `../../dist/latest` в контейнер `ctx-serve` с переменной `CTX_DOWNLOADS_DIR=/var/lib/ctx-downloads` для работы `/downloads/*`, `/install.sh` и `ctx upgrade`.

#### Scenario: Docker-конфигурация и Makefile настроены на dist/latest
- WHEN выполняется проверка `Makefile` и `deploy/docker/docker-compose.yml`
- THEN `Makefile` обновляет `dist/latest/` в цели `release` и создает `dist/latest` в `reload-cp`
- AND `deploy/docker/docker-compose.yml` задает `CTX_DOWNLOADS_DIR: /var/lib/ctx-downloads` и монтирует `../../dist/latest:/var/lib/ctx-downloads:ro`

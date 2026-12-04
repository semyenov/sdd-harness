# Возможность: remote-sdd-harness

## ADDED Requirements

### Requirement: Живая проверка доступности сокета при автозапуске локального harnessd
При подготовке локального окружения агента с включенным автозапуском `ctx` MUST проверять доступность Unix-сокета подключением (`net.DialTimeout`), а не только наличием файла, чтобы битый сокет после падения демона инициировал перезапуск `harnessd` до срабатывания хуков.

#### Scenario: Битый файл сокета инициирует автоматический перезапуск harnessd
- **GIVEN** на диске существует файл сокета без слушающего процесса `harnessd`
- **WHEN** `ctx` подготавливает локальное окружение агента с `NoAutoStart=false`
- **THEN** `ctx` определяет недоступность сокета, запускает `harnessd` и дожидается приема подключений до возврата команды агента

### Requirement: Цель make agent обеспечивает доступность локального harnessd
При запуске агента через `make agent` в репозитории с локальной конфигурацией хуков (`.agents/hooks.json` или `.codex/hooks.json`) и собранным `./bin/harnessd` цель `make agent` SHALL обеспечивать запуск `harnessd` на целевом сокете перед выполнением CLI агента, тогда как `make agent-status` MUST оставаться строго read-only и не запускать процессы.

#### Scenario: make agent запускает harnessd при наличии хуков и отсутствии сокета
- **GIVEN** в репозитории есть `.agents/hooks.json`, собран `./bin/harnessd`, а `/tmp/sdd-harnessd.sock` не слушает
- **WHEN** разработчик запускает `make agent`
- **THEN** `harnessd` запускается и начинает слушать `/tmp/sdd-harnessd.sock` до запуска агента, а `make agent-status` не запускает сервисы

### Requirement: Сохранение материализованных материалов контекста при смене фазы на той же спецификации
`harness.MaterializeContext` SHALL поддерживать сохранение существующих файлов `.context/materials/` и их индекса `## Materialized Context Files` в `.context/brief.md` при повторной материализации той же спецификации без передачи нового списка материалов.

#### Scenario: Переключение фазы на той же спецификации сохраняет материалы
- **GIVEN** в worktree заполнены `.context/materials/` и их индекс в `.context/brief.md` для `spec_slug="demo"`
- **WHEN** вызывается `MaterializeContext` с `PreserveMaterials=true` и пустым `Materials` для `spec_slug="demo"`
- **THEN** файлы в `.context/materials/` сохраняются на диске, а `.context/brief.md` сохраняет их записи вместо `(none)`

### Requirement: Сохранение существующих MCP-заголовков авторизации при пустых переменных токенов
При перезаписи конфигурации MCP (`WriteWorktreeMCP`) для `agy` или `pigo` с пустыми `cpToken` или `ovAPIKey` система MUST сохранять уже настроенные заголовки `Authorization` и `X-API-Key` для того же URL сервера вместо их удаления.

#### Scenario: Запуск pigo через ctx без переменных токенов сохраняет существующие MCP-заголовки
- **GIVEN** в `.pi-go/config.json` для `sdd-control-plane` задан заголовок `Authorization`, а для `openviking` -- заголовок `X-API-Key`
- **WHEN** `WriteWorktreeMCP` выполняется для `pigo` с пустыми `cpToken` и `ovAPIKey` для тех же URL
- **THEN** оба заголовка `Authorization` и `X-API-Key` сохраняются в `.pi-go/config.json`

# Specification: consolidate-two-binaries

## ADDED Requirements

### Requirement: Раздача релизных артефактов dist/latest из Docker CTX Hub
Цель `make release` MUST копировать собранные бинарники и `checksums.txt` в стабильный каталог `dist/latest/`, а `deploy/docker/docker-compose.yml` MUST монтировать `../../dist/latest` в контейнер `ctx-serve` с переменной `CTX_DOWNLOADS_DIR=/var/lib/ctx-downloads` для работы `/downloads/*`, `/install.sh` и `ctx upgrade`.

#### Scenario: Docker-конфигурация и Makefile настроены на dist/latest
- WHEN выполняется проверка `Makefile` и `deploy/docker/docker-compose.yml`
- THEN `Makefile` обновляет `dist/latest/` в цели `release` и создает `dist/latest` в `reload-cp`
- AND `deploy/docker/docker-compose.yml` задает `CTX_DOWNLOADS_DIR: /var/lib/ctx-downloads` и монтирует `../../dist/latest:/var/lib/ctx-downloads:ro`

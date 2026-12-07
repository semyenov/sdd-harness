# Capability: docker-runtime-and-proxy

## REMOVED Requirements

### Requirement: Сборка и поставка Web SPA в контейнере control-plane и Makefile
Контейнер `control-plane` и `Makefile` MUST НЕ собирать и НЕ поставлять удаленный Web SPA (`ui/web`).

#### Scenario: Legacy Web SPA build requirement removed
- **GIVEN** каталог `ui/web/` удален из репозитория, а браузерный UI рендерится на чистом Go внутри `control-plane`
- **WHEN** спецификация `docker-runtime-and-proxy` синхронизируется с актуальной архитектурой
- **THEN** устаревшее требование сборки `ui/web` удалено из базовой спецификации

### Requirement: Поставка собранного Web UI в быстрых и локальных Docker-образах control-plane
Локальные и быстрые Docker-образы `control-plane` MUST НЕ зависеть от сборки `ui/web` (`oven/bun`, `web-stage-fast`).

#### Scenario: Legacy fast Web UI stage requirement removed
- **GIVEN** Web SPA заменен на pure-Go SSR страницы `/inbox`, `/tasks`, `/t/{id}`, `/p/{id}`, `/specs`
- **WHEN** спецификация `docker-runtime-and-proxy` архивируется
- **THEN** устаревшее требование `web-stage-fast` удалено из базовой спецификации

# Capability: team-web-ui

## REMOVED Requirements

### Requirement: Опциональный Web SPA-клиент команды (`ui/web/`) с аутентификацией и RBAC
The legacy React/Vite/Bun Web Portal SPA under `ui/web/` SHALL be removed and superseded by pure-Go per-action pages (`action-pages`), eliminating all Node/Bun/Vite runtime and build requirements for `control-plane`.

#### Scenario: Отсутствие каталога ui/web и целей web-* в Makefile
- **GIVEN** репозиторий после удаления legacy Web-панели
- **WHEN** разработчик запускает `make check` или собирает `control-plane`
- **THEN** сборка и проверки выполняются без каталога `ui/web/` и без вызовов `bun`/`vite` для Web SPA.

# Capability: fast-docker-web-ui

## Requirements

### Requirement: fast-docker-web-ui
The system SHALL implement fast-docker-web-ui as specified in this change.

#### Scenario: Primary workflow succeeds
- **GIVEN** the required inputs are configured
- **WHEN** the fast-docker-web-ui workflow is executed
- **THEN** the system produces the expected verified result

# Capability: fast-docker-web-ui

## REMOVED Requirements

### Requirement: fast-docker-web-ui
The Bun/Vite Web SPA Docker staging pipeline (`web-stage-fast`, `web-builder`, `/var/lib/sdd/web`) SHALL be removed from `Makefile` and `deploy/docker/Dockerfile.control-plane*` so fast Docker rebuilds of `control-plane` copy only the statically compiled Go binary.

#### Scenario: Сборка Docker-образа control-plane без Node/Bun и без /var/lib/sdd/web
- **GIVEN** обновленные `Makefile` и `deploy/docker/Dockerfile.control-plane*`
- **WHEN** выполняется `make build-linux` или инспекция Dockerfile `control-plane`
- **THEN** в `Makefile` и Dockerfile отсутствуют цели `web-stage-fast`, стадия `web-builder` и переменная `CONTROL_PLANE_WEB_DIST_DIR`.

# Delta Specification: team-hub-and-auth

## ADDED Requirements

### Requirement: Configurable Base Image for Fast Local ctx-serve Build

`deploy/docker/Dockerfile.control-plane.fast` and `deploy/docker/docker-compose.fast.yml` MUST allow overriding the base Alpine image via the `ALPINE_IMAGE` build argument while defaulting to `alpine:3.21`.

#### Scenario: Default base image when ALPINE_IMAGE is unset

- **GIVEN** the host environment does not define `ALPINE_IMAGE`
- **WHEN** `docker compose -f deploy/docker/docker-compose.yml -f deploy/docker/docker-compose.fast.yml config` is rendered
- **THEN** `services.ctx-serve.build.args.ALPINE_IMAGE` SHALL resolve to `alpine:3.21`

#### Scenario: Custom base image override via ALPINE_IMAGE

- **GIVEN** the host environment sets `ALPINE_IMAGE=alpine:latest` (or a corporate registry mirror)
- **WHEN** `docker compose -f deploy/docker/docker-compose.yml -f deploy/docker/docker-compose.fast.yml config` is rendered
- **THEN** `services.ctx-serve.build.args.ALPINE_IMAGE` SHALL resolve to `alpine:latest` and `Dockerfile.control-plane.fast` SHALL use `FROM ${ALPINE_IMAGE}`

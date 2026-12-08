# Capability: multirepo-control-plane-api-and-cli

## ADDED Requirements

### Requirement: Huma v2 API реестра репозиториев и графа C4-архитектуры
When клиент вызывает `POST /api/v1/repos/register`, `GET /api/v1/repos` или `GET /api/v1/architecture/graph`, `ctx-serve` SHALL сохранять манифест репозитория, обновлять `repo_dependencies`, вычислять `drifted` против `approved_sha256` и возвращать граф `nodes`/`edges` вместе с Mermaid-диаграммой `flowchart LR`.

#### Scenario: Регистрация репозиториев и получение графа с `CONTRACT DRIFT`
- **GIVEN** поставщик `riskint/ri-schemas` с утвержденным контрактом `bki-event` (`approved_sha256 = "sha-v2"`)
- **WHEN** регистрируется потребитель `riskint/ri-adapter` с `pinned_sha256 = "sha-v1"` через `POST /api/v1/repos/register` и запрашивается `GET /api/v1/architecture/graph`
- **THEN** в графе присутствует ребро с `drifted=true` и в `mermaid` отражен дрифт контракта

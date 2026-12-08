# Capability: web-ui-architecture-map

## ADDED Requirements

### Requirement: Браузерная Go SSR страница `/architecture` с картой репозиториев и `CONTRACT DRIFT`
When авторизованный пользователь открывает `GET /architecture`, `ctx-serve` SHALL рендерить Go SSR страницу со списком зарегистрированных репозиториев, фильтрацией по `?stack=` и `?drifted=1`, бейджами `CONTRACT DRIFT` и копируемой Mermaid-диаграммой `flowchart LR`.

#### Scenario: Страница `/architecture` отображает репозитории, фильтрует по стеку и подсвечивает дрифт
- **GIVEN** зарегистрированные репозитории `riskint/ri-schemas` (`jvm`) и `sdd-harness` (`go`) и зависимость с `drifted=true`
- **WHEN** авторизованный пользователь запрашивает `/architecture` и `/architecture?stack=jvm&drifted=1`
- **THEN** страница возвращает 200 OK с CSP, карточками, бейджем `CONTRACT DRIFT` и блоком `flowchart LR`

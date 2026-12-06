# Capability: team-context-hub

## ADDED Requirements

### Requirement: Изоляция серверных маршрутов страниц действий и ревью от Web SPA
`control-plane` SHALL register `/p/...` and `/review/...` directly on the HTTP router before the Web SPA fallback handler and reserve both prefixes in `isReservedBackendPath`, ensuring action pages and task decision review pages operate independently of whether `ui/web/dist` is built or mounted.

#### Scenario: Неизвестный маршрут под /p/ или /review/ не перехватывается Web SPA
- **GIVEN** `control-plane` со смонтированным каталогом `ui/web/dist`
- **WHEN** клиент запрашивает несуществующий путь `GET /p/00000000-0000-0000-0000-000000000000` или `GET /review/not-a-uuid`
- **THEN** сервер возвращает `404 Not Found` (или `400 Bad Request` для невалидного UUID), а не `index.html` Web SPA.

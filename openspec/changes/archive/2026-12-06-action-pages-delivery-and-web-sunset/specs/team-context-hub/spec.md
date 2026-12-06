# Capability: team-context-hub

## REMOVED Requirements

### Requirement: Раздача собранного Web SPA на одном origin без перехвата API и MCP
`control-plane` SHALL no longer mount or serve a static Web SPA directory (`CONTROL_PLANE_WEB_DIST_DIR`, `web_static.go`), serving only API, MCP, health, and pure-Go action/review HTML pages (`/p/{id}`, `/review/{id}`) while preserving `sdd_session` cookie authentication and CSRF protection.

#### Scenario: Несуществующий маршрут возвращает 404 без SPA fallback
- **GIVEN** запущенный `control-plane` без `ui/web/` и без `web_static.go`
- **WHEN** клиент запрашивает `GET /` или `GET /p/00000000-0000-0000-0000-000000000000` (с авторизацией) или `GET /review/not-a-uuid`
- **THEN** сервер возвращает `404 Not Found` (или `400 Bad Request` для невалидного UUID), не отдавая HTML SPA-оболочки, а `GET /p/{id}`, `POST /p/{id}/respond`, `GET /review/{id}` и `POST /api/v1/auth/session` работают штатно.

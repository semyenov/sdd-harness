# Capability Delta: team-context-hub

## ADDED Requirements

### Requirement: Редакционная таблица участников и компактное меню управления на `/team`
The `/team` SSR page SHALL render team members in a dedicated aligned table layout (`.tg-team-table` with header row and per-member rows showing monogram avatar, display name, click-to-copy actor ID, localized role badge, active/deactivated status, and concise date) rather than flat multi-button rows. Administrative per-actor actions (role update, token rotation, activate/deactivate) SHALL be grouped inside a compact per-row disclosure menu (`.tg-team-menu`), the create-actor form SHALL reside in a collapsible top toolbar disclosure (`.tg-team-add`, auto-opened on validation error), and the deactivate control for the sole active administrator SHALL be visibly disabled in the UI while retaining server-side `409` enforcement and all existing CSRF, `actionPageCSP`, `Cache-Control: no-store`, and `hx-history="false"` invariants.

#### Scenario: Чистая редакционная таблица `/team` с компактным меню действий и свернутой формой добавления
- **GIVEN** аутентифицированный администратор открывает `GET /team` в репозитории с одним активным `admin`, одним `member` и одним деактивированным участником
- **WHEN** сервер рендерит HTML-страницу `/team`
- **THEN** ответ содержит выровненную таблицу `.tg-team-table` с аватарами-монограммами, локализованными ролями (`Админ`, `Участник`), статусом `Деактивирован`, компактным меню `.tg-team-menu` для строк и свернутым блоком `.tg-team-add` для создания участника, при этом кнопка деактивации для единственного активного администратора отключена (`disabled`), а заголовки `Content-Security-Policy: actionPageCSP` и `Cache-Control: no-store` сохранены

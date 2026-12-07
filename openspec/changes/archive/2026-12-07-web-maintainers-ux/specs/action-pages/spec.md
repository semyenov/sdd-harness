# Capability: action-pages

## ADDED Requirements

### Requirement: Компактное inline-управление мейнтейнерами возможностей на `/specs`
When an authenticated user opens `GET /specs`, `control-plane` SHALL display the assigned maintainer badge on each specification card when present, SHALL render a compact list of all known capabilities (union of registered specification slugs and `capability_maintainers` entries) showing each capability's current maintainer, and for `admin` users SHALL render inline per-capability `<select>` + save/remove forms (with CSRF protection) plus a compact single-row custom capability form with a `<datalist>` of existing capabilities, while hiding all mutation forms from non-admin users.

#### Scenario: Администратор видит компактную матрицу capabilities с предвыбранными мейнтейнерами и datalist
- **GIVEN** спецификация со slug `action-pages` (назначен мейнтейнер `dev-1`) и спецификация `tui-cli` (без мейнтейнера), а пользователь авторизован с ролью `admin`
- **WHEN** администратор открывает `GET /specs`
- **THEN** карточка `action-pages` отображает бейдж мейнтейнера, секция `MAINTAINERS` содержит строки для обеих capabilities с inline-формами `POST /specs/maintainers` (с предвыбранным `dev-1` для `action-pages`), кнопкой снятия для назначенной capability и компактной формой добавления с `<datalist id="maint-capabilities-list">`.

#### Scenario: Не-администратор видит текущих мейнтейнеров в режиме только чтения
- **GIVEN** пользователь с ролью `member` или `viewer` открывает `GET /specs`
- **WHEN** страница рендерится
- **THEN** пользователь видит бейджи и список текущих мейнтейнеров, но страница не содержит форм `POST /specs/maintainers` и `POST /specs/maintainers/delete`.

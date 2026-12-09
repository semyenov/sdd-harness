# Delta Specification: action-pages (rebrand-ui-cli-to-ctx)

## ADDED Requirements

### Requirement: Единый бренд CTX / CTX Hub в веб-UI, уведомлениях и пользовательском выводе CLI
All Go SSR pages (`/login`, `/inbox`, `/tasks`, `/specs`, `/proposals`, `/agents`, `/architecture`, `/events`, `/team`, `/p/{id}`, `/t/{id}`) SHALL display `CTX` as the product brand in the top navigation bar and `<title>` suffixes, SHALL refer to the central server as `CTX Hub` in user-facing UI hints and CLI status/help output, and desktop notifications SHALL use `CTX` in their title, while preserving backward compatibility for Go module paths, environment variables (`CONTROL_PLANE_URL`, `SDD_*`), HTTP routes, and `argv[0]` binary dispatch (`harnessd`/`harness-hook`).

#### Scenario: Веб-UI отображает бренд CTX и CTX Hub без устаревших названий SDD Harness / control-plane
- **GIVEN** сервер `ctx-serve` запущен с обновленными шаблонами
- **WHEN** пользователь открывает `/login`, `/inbox`, `/tasks`, `/specs`, `/proposals`, `/agents`, `/architecture`, `/events` и `/team`
- **THEN** шапка навигации и `<title>` содержат `CTX`, тексты подсказок используют `CTX Hub`, и в отрендеренном HTML этих страниц отсутствуют строки `SDD Harness` и `control-plane`.

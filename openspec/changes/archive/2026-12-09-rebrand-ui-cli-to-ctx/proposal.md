---
wave: 1
depends_on: []
owned_paths:
  - internal/api/page_templates.go
  - internal/api/templates/
  - internal/api/rebrand_ctx_test.go
  - internal/harness/notify.go
  - cmd/ctx/
  - cmd/ctx-serve/
  - openspec/architecture.yaml
  - README.md
---
# Proposal: Переименование UI, CLI, уведомлений и документации в бренд CTX / CTX Hub / CTX Daemon (rebrand-ui-cli-to-ctx)

## Why

Названия `SDD Harness`, `control-plane`, `harnessd` и `harness-hook` в веб-интерфейсе, заголовках страниц, системных уведомлениях, CLI-подсказках, диаграмме `/architecture` и документации перегружены внутренним инфраструктурным жаргоном и не совпадают с реальными бинарниками `ctx` / `ctx-serve` и каталогом `.ctx/`.

Пользователю нужен чистый, лаконичный и консистентный нейминг вокруг **CTX** на видимом слое (UI, CLI-тексты, уведомления, `openspec/architecture.yaml` и `README.md`) без ломающих изменений Go-модуля (`github.com/sdd-harness/sdd-harness`), внутренних пакетов (`internal/harness`), env-переменных (`CONTROL_PLANE_URL`, `SDD_*`) и `argv[0]`-совместимости (`harnessd`/`harness-hook`).

## What Changes

1. **Веб-UI (`internal/api/page_templates.go`, `internal/api/templates/*.html`, `internal/api/templates/ui_enhance.js`):**
   - Бренд в шапке навигации и на странице входа: `SDD Harness` -> `CTX` (вход: `Вход в CTX`).
   - Заголовки `<title>` всех SSR-страниц (`/inbox`, `/tasks`, `/specs`, `/proposals`, `/agents`, `/architecture`, `/events`, `/team`, `/p/{id}`, `/t/{id}`, `/login`): `— SDD Harness` -> `— CTX`.
   - Тексты подсказок с `control-plane` (`team.html`, `ui_enhance.js`) -> `CTX Hub`.
2. **Системные уведомления (`internal/harness/notify.go`):**
   - Заголовки уведомлений: `SDD Harness — требуется ответ` -> `CTX — требуется ответ`, `SDD Harness -- тестовое уведомление` -> `CTX -- тестовое уведомление`.
3. **CLI-тексты и справка (`cmd/ctx/*.go`, `cmd/ctx-serve/*.go`):**
   - Пользовательские сообщения, `help`-описания и статусы (`ctx status`, `ctx doctor`, `ctx sync`, `ctx agent ...`, `ctx apply`, `ctx-serve`): `control-plane` / `Control Plane` -> `CTX Hub`, `harnessd` -> `CTX Daemon (ctx daemon)` (в текстах справки/статусов, без изменения имен команд, флагов, env-переменных и `argv[0]`-совместимости).
4. **Архитектурный манифест и документация (`openspec/architecture.yaml`, `README.md`):**
   - В `openspec/architecture.yaml`: `display_name: CTX`, `c1.system: CTX`, контейнеры `ctx-hub` (вместо `control-plane`), `ctx`, `ctx-daemon` (вместо `harnessd`), `ctx-hook` (вместо `harness-hook`) — сохраняя `repo_id` и все C3-правила `components`.
   - В `README.md`: обновить видимые продуктовые названия (`CTX`, `CTX Hub`, `CTX Daemon`, `CTX Hook`), сохранив технические команды и пути.
5. **Тесты (`internal/api/rebrand_ctx_test.go`):**
   - Проверить отсутствие `SDD Harness` и `control-plane` в рендере основных SSR-страниц (`/login`, `/inbox`, `/tasks`, `/specs`, `/proposals`, `/agents`, `/architecture`, `/events`, `/team`) и наличие бренда `CTX` / `CTX Hub`.

## Boundaries & Constraints

- **Не ломать:** Go-модуль `github.com/sdd-harness/sdd-harness`, имена Go-пакетов (`internal/harness`), env-переменные (`CONTROL_PLANE_URL`, `SDD_*`), JSON API контракты, пути `/api/v1/*`, и `argv[0]` совместимость для `harnessd`/`harness-hook`.

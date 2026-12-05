# Возможность: tui-cli

## ADDED Requirements

### Requirement: Единый read-only брифинг командой ctx brief
CLI `ctx` SHALL предоставлять команду `ctx brief [--dir .] [--json]`, которая за один read-only вызов без раскрытия секретов или сырого `.context/session.json` возвращает состояние текущего worktree (ветка, чистота, фаза SDD, закрепленная спецификация, флаги `SPEC DRIFT` и `LOCAL SPEC CHANGED`), активные изменения OpenSpec с прогрессом `tasks.md`, связанные worktree, список файлов `.context/materials/`, рекомендуемый шаг (`SkillStep` и `NextStep`) и состояние доступности `control-plane` и `OpenViking`.

#### Scenario: ctx brief собирает единую сводку worktree, связанных задач и здоровья control-plane
- **GIVEN** репозиторий с активным изменением OpenSpec, материализованным `.context/materials/` и доступным `control-plane`
- **WHEN** агент запускает `ctx brief --dir <repo> --json`
- **THEN** команда возвращает валидный JSON со сведениями о ветке, фазе, активных изменениях, материалах, следующем шаге и статусе `control_plane.reachable=true`

### Requirement: Полное покрытие операций контекста, предложений и проверок через CLI ctx
CLI `ctx` SHALL предоставлять команды `ctx pack <query> [--spec <slug>] [--limit N] [--full] [--json]` (вызывающую `POST /api/v1/context/pack`), `ctx spec get <slug> [--json]` (вызывающую `GET /api/v1/specs/{slug}`), `ctx proposal create --kind <note|decision|spec_delta> --title ... --body ... [--json]` (вызывающую `POST /api/v1/proposals`) и `ctx check [--dir .] [--json]` (выполняющую `.harness/checks.json`), чтобы агент мог проходить весь жизненный цикл без `curl` и без прямых вызовов MCP.

#### Scenario: Агент запрашивает пакет контекста, читает спецификацию, создает предложение и запускает проверки через ctx
- **GIVEN** доступный `control-plane` и worktree с `.harness/checks.json`
- **WHEN** выполняются `ctx pack`, `ctx spec get`, `ctx proposal create` и `ctx check`
- **THEN** каждая команда возвращает структурированный результат соответствующего API или шага проверки

### Requirement: Безопасное авторазрешение локального токена control-plane только для loopback
Когда `--token` и переменные окружения токена не заданы, `ctx` SHALL автоматически считывать локальный токен из ближайшего `deploy/docker/.env` исключительно при обращении к loopback-URL (`127.0.0.1`, `localhost`, `::1`), не записывая токен в `UserConfig`, не выводя его в stdout/stderr и MUST NOT отправляя его на не-loopback адреса.

#### Scenario: Локальный токен из deploy/docker/.env используется для 127.0.0.1 и не используется для удаленного URL
- **GIVEN** в `deploy/docker/.env` задан `AGENT_CONTROL_PLANE_TOKEN` и в окружении нет `CONTROL_PLANE_TOKEN`
- **WHEN** вызывается `ResolveLocalToken` для `http://127.0.0.1:8799` и для `https://cp.example.com`
- **THEN** для `http://127.0.0.1:8799` возвращается токен из `.env`, а для `https://cp.example.com` возвращается пустая строка

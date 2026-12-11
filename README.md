# CTX

> **Установка и портал:** https://semyenov.github.io/sdd-harness/ | **Релизы:** https://github.com/semyenov/sdd-harness/releases | **История изменений:** [CHANGELOG.md](CHANGELOG.md) | **Внедрение в команде:** [docs/TEAM_ROLLOUT.md](docs/TEAM_ROLLOUT.md)

Командный harness для **Spec-Driven Development (SDD)**, в котором люди и параллельные ИИ-агенты (**agy**, **Codex**, **pi-go**) работают в одном репозитории без амнезии между сессиями, «информационного тумана» и гонок за файлами. Весь стек упакован в **два статических Go-бинарника (`ctx` + `ctx-serve`, `go 1.26+`)** — без Node.js, Bun, TypeScript и Python.

## Зачем CTX

- **Спецификация до кода, без подгонки тестов:** каждое изменение проходит `OpenSpec` -> `CHECKPOINT 1` (заморозка спеки по SHA-256) -> реализацию -> независимое ревью -> `CHECKPOINT 2` -> архивацию. Никакого тихого дрейфа требований и правок ассертов «лишь бы сборка позеленела».
- **Исполняемый C4 вместо мёртвых диаграмм в Confluence:** границы C3-пакетов живут в `openspec/architecture.yaml`, а `ctx agent arch check` проверяет их механически; ворота `ctx hook` (`<25 ms`, fail-closed) ловят секреты и обход фаз без «синдрома кнопки „Да“».
- **Параллельные агенты без хаоса:** каждая задача изолирована в своём `git worktree`, переписка идёт с адресацией `From`/`To` (`<actor>@human` vs `<agent>@<worktree>`), а `CTX Daemon` сам доставляет ответы человека всем подписанным агентам (`task_subscriptions`).
- **Два статических Go-бинарника:** на ноутбук ставится один `ctx` (CLI, `ctx daemon`, `ctx hook <25 ms`, Inline TUI и встроенный навык `ctx`), на сервере команды крутится один `ctx-serve` (Huma v2 REST API, SSR Web UI v2, MCP `/mcp`, PostgreSQL 17, OpenViking).

---

## Быстрая установка (30 секунд, без Go и Docker на ноутбуке)

### 1. Установить CLI `ctx` (с проверкой SHA-256)

```sh
# macOS и Linux (из GitHub Releases)
curl -fsSL https://semyenov.github.io/sdd-harness/install.sh | sh

# Или напрямую с корпоративного сервера команды
curl -fsSL https://ctx.company.internal/install.sh | sh
```

Windows (PowerShell):

```powershell
irm https://semyenov.github.io/sdd-harness/install.ps1 | iex
```

### 2. Подключиться к командному Hub

Администратор добавляет участника в `/team` и передаёт одноразовую команду (токен идёт через `--token-stdin` и не попадает в историю шелла):

```sh
printf '%s\n' '<one-time-token>' | ~/.local/bin/ctx setup --url https://ctx.company.internal --token-stdin
ctx doctor
```

`ctx setup` автоматически сохраняет профиль (`0600`), устанавливает навык `ctx` для `agy`, `codex` и `pi-go`, настраивает MCP и запускает фоновый `ctx daemon` (`launchd` / `systemd --user`).

### 3. Подключить существующий (brownfield) репозиторий

```sh
ctx init                  # переносимые хуки (.agents/hooks.json, .codex/hooks.json)
ctx agent discover --dir . # read-only скан стека, модулей, БД, тестов и CI
```

Если репозиторий ещё без базового контекста, при первом запуске агента `ctx agent brief` автоматически направит его на `step-00-brownfield-discover.md`, чтобы подготовить `openspec/architecture.yaml`, компактный `AGENTS.md` и baseline-спеки через `CHECKPOINT`.

### Обновление и диагностика

```sh
ctx upgrade          # самообновление с fail-closed проверкой SHA-256
ctx doctor --fix     # диагностика и автопочинка среды
```

---

## Ключевые возможности `v0.5.0`

| Область | Что есть из коробки |
| --- | --- |
| **Web UI v2 (`ctx-serve`)** | Pure Go `templ` + `templUI` + Tailwind CSS v4 (Warm Stone + Terracotta, light/dark), 5-цветная семантическая палитра, HTMX + `idiomorph`, строгий CSP, HTML-страницы ошибок (`404`/`403`/`500`), `Cmd/Ctrl+K` с векторным поиском, верхний переключатель документов `[data-doc-tabs]` и двухуровневый переключатель Project -> Repository |
| **Единые канонические URL (`sdd-101`)** | Самодостаточные проектные и репозиторные адреса `/<project>/tasks/<key>`, `/<project>/architecture`, `/<project>/<repo>/architecture`, `/<project>/<repo>/specs/<slug>` и история ревизий `/revisions/<rev>` с защитой от коллизий и редиректами со старых плоских путей (`/inbox`, `/tasks`, `/proposals`, `/specs`, `/adrs`, `/pages/{id}`, `/reviews/{id}`, `/timeline`, `/agents`, `/team`) |
| **Сквозная связность C1-C4, Specs и Tasks** | Pure-Go C1-C4 трассировщик кода с 4 типами оснований ребер (`EdgeEvidenceKind`: `manifest_declaration`, `allowed_import`, `code_symbol`, `di_wiring`) и обратным разрешением `ReverseResolveC4` (`SDD-100`), граф связей `task_spec_links` / `admissions.task_id` / доказательств сценариев (`SDD-99`), первоклассные ADR (`/adrs`), 3 факта завершения (`0e838558`) и сводка продолжения (`adea3ba4`) |
| **Почта, подписки и параллельные агенты** | Почтовые адреса `From`/`To`, авто-создание задачи при утверждении proposal, `task_subscriptions`, доставка сообщений человека подписанным агентам через `CTX Daemon` с одноэкземплярным `flock` и синхронизированным `AuditSpool` |
| **Brownfield, OpenSpec и источники** | `ctx agent discover --generate-drafts`, `canonical_capabilities`, исполняемая C4-архитектура (`openspec/architecture.yaml`, `ctx agent arch check`), авто-возобновление после `CHECKPOINT 1` (`ctx agent page wait`), Confluence DC с пагинацией и retry/backoff, отзыв по `.ctxignore` |
| **Inline TUI (`ctx`)** | Bubble Tea v2 помощник в терминале с палитрой Warm Stone + Terracotta, русской раскладкой хоткеев и быстрым триажем `a`/`r` |
| **Безопасность и надежность** | Fail-closed сканирование секретов и PII (включая заголовки коннекторов и санитизацию PAT в `/api/v1/sources`), RBAC (`/repos/register`, `/adrs/{id}/approve`), `WithActorIdentity` на `/mcp`, allowlist `Host` в `/install.sh`, защита от symlink escape, quote-aware fail-closed shell allowlist, подписи Ed25519 и структурированные классы ошибок River/OpenViking |

---

## Карта документации

| Документ | О чём |
| --- | --- |
| [docs/why-ctx-and-concepts.md](docs/why-ctx-and-concepts.md) | Почему «просто чат с агентом» ломается в команде, на каких компромиссах собран CTX и на какие исследования (2025–2026) опирается |
| [docs/TEAM_ROLLOUT.md](docs/TEAM_ROLLOUT.md) | План внедрения в команде: топология, TLS/SSE, GitHub Releases, `/downloads`, роли и 4-недельный rollout |
| [docs/quickstart-and-demo.md](docs/quickstart-and-demo.md) | Локальный запуск стека `ctx-*` и первый сквозной цикл за 5 минут |
| [docs/architecture.md](docs/architecture.md) | C4-архитектура, Web UI v2, схема PostgreSQL 17, `task_subscriptions` и OpenViking |
| [docs/workflow-and-collaboration.md](docs/workflow-and-collaboration.md) | SDD-цикл, чекпоинты, почтовая адресация `From`/`To`, подписки и `/timeline` |
| [docs/context-and-knowledge.md](docs/context-and-knowledge.md) | Brownfield Discovery (BMAD), JIT `ctx agent pack`, векторный поиск `Cmd+K` |
| [docs/security-and-resilience.md](docs/security-and-resilience.md) | Fail-closed секреты, строгий CSP, `--token-stdin`, `checksums.txt` |
| [docs/walkthrough.md](docs/walkthrough.md) | Пошаговый пример реальной задачи от `ctx agent start --why` до финализации |
| [CHANGELOG.md](CHANGELOG.md) | История релизов в формате Keep a Changelog (`v0.5.0` и ранее) |
| [docs/ROADMAP.md](docs/ROADMAP.md) | Статус волн развития CTX, выполненных инициатив и следующих этапов |
| [docs/ctx-team-presentation.md](docs/ctx-team-presentation.md) | Презентация для знакомства команды с CTX |

---

## Сборка и разработка (для мейнтейнеров)

Требования: **Go 1.26+**, **Make**, **Docker Compose**.

```sh
make build                  # собрать bin/ctx и bin/ctx-serve
make install-local          # установить bin/ctx, симлинки навыков и LaunchAgent
make up-local               # поднять стек (ctx-postgres, ctx-serve, ctx-openviking, ctx-llm-proxy)
make check                  # go vet, go test -race ./... и ctx agent spec validate
ctx agent arch check --dir . # проверить C4-манифест и C3-границы пакетов
make release VERSION=v0.5.0 # собрать кросс-платформенные бинарники + checksums.txt в dist/
```

При пуше тега `v*` workflow [`.github/workflows/release.yml`](.github/workflows/release.yml) автоматически прогоняет тесты, собирает бинарники под `darwin`/`linux` (`arm64`/`amd64`), `checksums.txt`, `install.sh` / `install.ps1` и публикует GitHub Release.

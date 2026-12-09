# CTX

> **Установка и документация:** https://semyenov.github.io/sdd-harness/ · **Релизы:** https://github.com/semyenov/sdd-harness/releases

Платформа общего командного контекста (**CTX Hub**) и локальный/удаленный контур (**CTX Daemon** / **CTX Hook**) для Spec-Driven Development (SDD) с исполняемой C4-архитектурой, написанная на чистом Go (`go 1.26+`).

Проект поставляется в виде **двух бинарников**:

- **`ctx`** -- единый клиентский бинарник для ноутбука разработчика (CLI для человека и ИИ-агентов, локальный демон политик **CTX Daemon** `ctx daemon`, быстрый обработчик хуков **CTX Hook** `ctx hook` `<25 ms`, встроенный навык `ctx` через `go:embed`, `ctx setup`, `ctx init`, `ctx upgrade`, `ctx doctor --fix`, обратная совместимость по `argv[0]` для `harness-hook` и `harnessd`).
- **`ctx-serve`** -- единый серверный бинарник команды (**CTX Hub**: Huma v2 OpenAPI 3.1 REST API, SSE, Go SSR Web UI v2 на `templ` + `templUI` + Tailwind v4, Streamable HTTP MCP `/mcp`, River-воркеры Git/Confluence DC, Goose миграции PostgreSQL 17, OpenViking sync и раздача `/install.sh`, `/downloads/{file}`, `/api/v1/version`).

---

## Быстрый старт для нового участника команды (30 секунд, без Go и без клонирования)

Администратор создает участника на странице `/team` в веб-портале **CTX Hub** (`ctx-serve`) и нажимает **"Скопировать команду онбординга"** (одноразовый токен передается через `--token-stdin` и не попадает в историю шелла). Подробная инструкция по развертыванию и онбордингу команды находится в [docs/TEAM_ROLLOUT.md](docs/TEAM_ROLLOUT.md).

```sh
# 1. Установить один бинарник ctx с сервера команды (с проверкой SHA-256 по checksums.txt)
curl -fsSL https://ctx.team.internal/install.sh | sh

# Или скачать готовый бинарник нужной платформы с GitHub Releases (v0.2.0+)
# https://github.com/<org>/<repo>/releases

# 2. Один раз настроить рабочую станцию
printf '%s\n' '<one-time-token>' | ~/.local/bin/ctx setup --url https://ctx.team.internal --token-stdin
```

Что `ctx setup` делает автоматически на macOS и Linux:
- сохраняет профиль подключения в `~/.config/sdd-harness/credentials.json` (`0600`);
- распаковывает встроенный навык `sdd-harness` в `~/.gemini/config/skills/sdd-harness`, `~/.codex/skills/sdd-harness`, `~/.pi-go/skills/sdd-harness` и записывает `~/.codex/rules/sdd-harness.rules`;
- идемпотентно настраивает MCP-сервер `ctx` (`<url>/mcp`) в `~/.gemini/config/mcp_config.json` (сохраняя остальные серверы и очищая legacy `sdd-control-plane`) и `~/.codex/config.toml`;
- создает и запускает пользовательский сервис локального демона **CTX Daemon** (`ctx daemon run`, macOS LaunchAgent или Linux `systemd --user`) без хранения токенов в файлах сервиса.

### Подключение любого рабочего репозитория

```sh
# Переносимые хуки для всей команды (.agents/hooks.json и .codex/hooks.json с `ctx hook`)
ctx init

# Локальный режим без загрязнения git status (добавляет хуки в .git/info/exclude)
ctx init --local

# Сразу сгенерировать стартовый C4-манифест openspec/architecture.yaml
ctx init --arch

# Brownfield Discovery после ctx init: исследовать существующий репозиторий и подготовить контекст
ctx agent discover
```

### Обновление и самолечение среды

```sh
# Безопасное самообновление ctx с fail-closed проверкой SHA-256
ctx upgrade

# Диагностика и автопочинка (обновление skills, очистка зависших 0-байтных index.lock, проверка версии)
ctx doctor --fix
```

Когда агент публикует чекпоинт или вопрос (`/pages/{id}`), локальный **CTX Daemon** (`ctx daemon`) показывает нативное уведомление macOS/Linux (управляется `SDD_DESKTOP_NOTIFY=0|1`).

---

## Как работать с задачей в чате

Откройте **Codex или agy** в подключенном проекте. Оба агента используют встроенный навык `sdd-harness` и клиент `ctx`. Задача и ее требования хранятся в общем реестре, а участники могут работать в разных чатах.

| Кто | Что написать |
| --- | --- |
| Автор в Codex | "В проекте demo заведи CA-14 про сверку возврата. Подготовь черновик с требованием округлять сумму до двух знаков". |
| Коллега в agy | "В проекте demo покажи CA-14. Какие требования записаны? Какая версия утверждена?" |
| Любой участник | "Что мне поручено в проекте demo?" Агент ищет поручения под учетной записью участника. |

**Согласование.** В Codex или agy попросите показать решение по тикету. Откройте ссылку из ответа в своем браузере, сверьте версию и нажмите "Подтвердить показанное решение". Замена версии требует нового решения.

Для решения используйте личный профиль браузера вне доступа агента. При первом входе на страницу решения браузер создает ключ Ed25519 и показывает его открытую часть; администратор привязывает открытый ключ через `WORKFLOW_REVIEWER_KEYS` (`actor:base64`) в конфигурации `ctx-serve`.

---

## Исполняемая C4-архитектура и Multi-Repo

Каждый репозиторий может описывать свою архитектуру (уровни C1/C2/C3, канонический `repo_id`, `default_branch`, `kind`, `stack`, контракты `exposes`/`depends_on` и границы пакетов `components`) в едином файле `openspec/architecture.yaml`:

```sh
# Сгенерировать стартовый манифест из Git и пакетов проекта
ctx agent arch init

# Проверить манифест и детерминированные C3-границы Go (allowed_imports, транзитивный stdlib_only)
ctx agent arch check

# Зарегистрировать репозиторий и его зависимости в ctx-serve, посмотреть граф и CONTRACT DRIFT
ctx agent repo sync
ctx agent repo list
ctx agent repo graph --mermaid
```

`ctx agent check` автоматически включает проверку `openspec/architecture.yaml`, если файл присутствует в репозитории. Для не-Go стеков (`jvm`, `ts`, `python`, `infra`, `docs`) валидируется манифест и явно сообщается `c3_status="skipped_non_go"`.

---

## Рабочий процесс Spec-Driven (OpenSpec)

Все изменения начинаются в `openspec/`:

- `openspec/config.yaml` -- конфигурация и правила OpenSpec для проекта.
- `openspec/architecture.yaml` -- исполняемый C4-манифест и C3-границы компонентов.
- `openspec/specs/` -- базовые спецификации возможностей (обновляются при архивации изменений).
- `openspec/changes/` -- активные предложения изменений (`proposal.md`, `design.md`, `tasks.md`, `specs/<capability>/spec.md`).

---

## Сборка, локальный стенд и выпуск релизов (для мейнтейнеров)

Установите Go 1.26+ (как указано в `go.mod`), Make и Docker с плагином Compose:

```sh
# Собрать 2 бинарника: bin/ctx и bin/ctx-serve
make build

# Локальная установка bin/ctx (+ симлинки совместимости harnessd/harness-hook) и LaunchAgent
make install-local

# Поднять локальный стек (контейнеры ctx-postgres, ctx-serve, опционально ctx-openviking и ctx-llm-proxy; порт 127.0.0.1:8799)
make up-local

# Быстрая пересборка контейнера ctx-serve (~7 сек)
make reload-cp

# Собрать кросс-платформенный релиз (darwin/linux x arm64/amd64) + checksums.txt в dist/<version>/
make release VERSION=v0.2.0

# Остановить локальный стенд (том PostgreSQL сохраняется)
make down-local
```

При пуше тега `v*` workflow `.github/workflows/release.yml` автоматически собирает все 6 бинарников (`ctx-*`, `ctx-serve-*`) и `checksums.txt` и публикует GitHub Release. В закрытом контуре достаточно смонтировать `dist/<version>` в `CTX_DOWNLOADS_DIR` контейнера `ctx-serve`, чтобы заработали `GET /install.sh`, `GET /downloads/{file}` и `ctx upgrade`.

### Проверки и тесты

```sh
# Полная проверка: go vet, go test -race и валидация OpenSpec
make check

# Интеграционный тест PostgreSQL (на одноразовой БД)
docker run --rm -d --name sdd-test-postgres -e POSTGRES_PASSWORD=test -e POSTGRES_DB=sdd_test -p 127.0.0.1:55432:5432 postgres:17
until docker exec sdd-test-postgres pg_isready -U postgres -d sdd_test; do sleep 1; done
SDD_TEST_POSTGRES_DSN='postgres://postgres:test@127.0.0.1:55432/sdd_test?sslmode=disable' make test-postgres
docker stop sdd-test-postgres
```

---

## Веб-портал CTX Hub (Web UI v2) и CLI `ctx`

- **Web UI v2 (`templ` + `templUI` + Tailwind v4, `ctx-serve`, по умолчанию `http://127.0.0.1:8799`):**
  - Единая однострочная sticky-шапка с версионированными ассетами (`/assets/*`), автоперезагрузкой при смене хэша CSS/JS на `hx-boost`-переходах, заголовком `X-SDD-Version`, SSE-обновлением списков через HTMX, командной палитрой `Cmd/Ctrl+K` с векторным поиском по общему контексту и светлой/темной темой.
  - `/inbox` -- двухзонные входящие (`Требуют решения` + лента) с фильтрами по уровням гейтов `L0`-`L3`, почтовой адресацией `From`/`To`, подписками на треды, быстрым ответом `L1` и живым поиском `?q=`.
  - `/timeline` -- единая хронологическая лента событий, чекпоинтов, решений и обсуждений по проектам.
  - `/agents` -- операторский пульт активных worktree-сессий, прогресса задач, конфликтов файлов и живого бейджа в топбаре.
  - `/architecture` -- карта зарегистрированных репозиториев, фильтры по стеку/дрифту, бейджи `CONTRACT DRIFT` и копируемая Mermaid-диаграмма.
  - `/tasks`, `/proposals`, `/specs`, `/events`, `/team` -- единые фильтры, матрица мейнтейнеров, журнал событий и управление участниками с одноразовой командой онбординга.
  - `/specs/{slug}`, `/tasks/{id}`, `/pages/{id}`, `/reviews/{id}`, `/proposals/{id}` -- детальные страницы с однострочными вкладками OpenSpec, липкой панелью действий, структурированными замечаниями `annotations[]` и diff требований.
- **CLI `ctx`:**
  - Для человека: `ctx` (inlinehelper в TTY), `ctx setup`, `ctx init [--local|--arch]`, `ctx upgrade`, `ctx doctor [--fix]`, `ctx go [agy|codex|pigo]`, `ctx start <slug>`, `ctx status`, `ctx next [-r]`, `ctx done [-m]`, `ctx inbox`, `ctx approve`, `ctx reject`, `ctx search`, `ctx sync`, `ctx unlock`, `ctx daemon run|status`.
  - Для ИИ-агентов (`ctx agent ...`): `brief`, `discover`, `start`, `phase`, `task`, `team-task`, `log`, `propose`, `checkpoint`, `page`, `mail`, `spec`, `pack`, `search`, `proposal`, `check`, `diff`, `wave`, `finish`, `merge-sync`, `sync`, `lease`, `handoff`, `maintainers`, `audit`, `arch`, `repo`, `ov`.

# Внедрение CTX в команде

- **Зачем:** убрать амнезию между сессиями, «информационный туман», «синдром кнопки „Да“» и гонки за файлами, когда в одном репозитории работают 3–10 инженеров и параллельные ИИ-агенты.
- **Порог входа:** на сервере команды поднимается **один статический Go-бинарник `ctx-serve`**, на ноутбуке разработчика — **один статический Go-бинарник `ctx`**. Никакого Docker, Go, Python, Node.js и локальной БД у разработчиков.
- **Базовые концепции:** [Философия и концепты CTX](./why-ctx-and-concepts.md).

## 1. Топология

На сервере команды крутится один `ctx-serve` (`CTX Hub`), а на ноутбуках разработчиков — один статический Go-бинарник `ctx` (CLI, `ctx daemon` и хуки `<25 ms`).

```mermaid
flowchart LR
    subgraph Dev["Машина разработчика (macOS / Linux)"]
        IDE["agy / codex / pi-go"] --> Hook["ctx hook (<25ms)"]
        Hook --> Daemon["ctx daemon (launchd/systemd)"]
        CLI["ctx / ctx agent"] --> Daemon
    end

    subgraph Hub["Командный контур (HTTPS + Internal Net)"]
        LB["Reverse Proxy (TLS / OIDC / IP ACL)"] --> Serve["ctx-serve (:8080)"]
        Serve --> PG["ctx-postgres (PG 17 + River)"]
        Serve --> OV["ctx-openviking (:1933)"]
        OV --> Proxy["ctx-llm-proxy (:4000)"]
        Serve --> DL["/downloads (ctx-* + checksums.txt)"]
    end

    Daemon <-->|"HTTPS + SSE + Bearer"| LB
    CLI <-->|"HTTPS + Bearer"| LB
    IDE -.->|"Web UI (Cookie + CSRF)"| LB
```

### Жёсткие правила контура
- **PostgreSQL 17 — источник истины.** `ctx-openviking` — перестраиваемый поисковый индекс; сбой RocksDB не теряет ни спеки, ни треды.
- **Два статических Go-бинарника.** На ноутбуке — один `ctx` (CLI, `ctx daemon`, ворота `ctx hook <25 ms`, TUI и встроенный навык `.agents/skills/ctx`); на сервере команды — один `ctx-serve`. Никаких `venv`, `node_modules` и локального Docker.
- **Исполняемый C4 вместо мёртвых диаграмм в Confluence.** Границы C3-компонентов живут в `openspec/architecture.yaml` и проверяются детерминированно через `ctx agent arch check`, а не «на честном слове» в промпте.
- **Fail-closed безопасность.** Секреты и PII рубятся механически до отправки в `OpenViking` и `llm-proxy`; токены идут через `--token-stdin` и не светятся в `ps` или `history`.

---

## 2. Фаза 0: Инфраструктура (DevOps / Тимлид, 1-2 часа)

### 2.1. Сеть, TLS и прокси
1. Выделить внутренний DNS: `https://ctx.<company>.internal`.
2. Настроить TLS на корпоративном Ingress / Nginx / Caddy:
   - Для SSE (`/api/v1/events/stream`) отключить буферизацию (`proxy_buffering off;`, `X-Accel-Buffering: no;`) и задать `proxy_read_timeout 3600s;`, иначе `ctx daemon` и Web UI будут рвать соединение.
   - Ограничить доступ по VPN / IP ACL.
   - Пробрасывать `X-Forwarded-Proto: https` и `X-Forwarded-Host` для корректных ссылок в `/install.sh` и `/team`.

### 2.2. Доставка бинарников

Поддерживаются два канала для `ctx-{darwin,linux}-{arm64,amd64}`, `checksums.txt` и `install.sh`:

#### Канал A: GitHub Releases (быстрый старт и распределённые команды)
1. По тегу `v*` (например, `git push origin v0.2.0`) workflow `.github/workflows/release.yml`:
   - кросс-компилирует `ctx` и `ctx-serve` под `darwin/{arm64,amd64}` и `linux/{amd64,arm64}` с `-ldflags="-s -w -X main.Version=${GITHUB_REF_NAME}"`;
   - формирует `checksums.txt` (`sha256sum`);
   - публикует `scripts/install.sh` и бинарники в GitHub Release.
2. Установка на стороне разработчика:
   ```bash
   curl -fsSL https://github.com/<owner>/sdd-harness/releases/latest/download/install.sh | sh
   ```
   Для конкретной версии: `CTX_VERSION=v0.2.0 curl -fsSL .../install.sh | sh`.
3. Для приватных репозиториев: передать `GITHUB_TOKEN` или скачать через `gh release download v0.2.0`.

#### Канал B: Self-Hosted `/downloads` (закрытый контур без интернета)
`cmd/ctx-serve/downloads.go` раздаёт `/install.sh`, `/downloads/{file}` и `checksums.txt`:
1. Поместить `ctx-*` и `checksums.txt` в `CTX_DOWNLOADS_DIR=/var/lib/ctx/downloads` (зеркало из GitHub Releases или сборка в локальном CI).
2. Клиенты ставят и обновляют `ctx` напрямую с `https://ctx.company.internal/install.sh` и через `ctx upgrade`.

### 2.3. Секреты, бэкапы и мониторинг
- Хранить `CONTROL_PLANE_BOOTSTRAP_TOKEN`, `POSTGRES_PASSWORD`, `LLM_API_KEY`, `CONFLUENCE_PAT` в Vault / Docker Secrets (не в git).
- Настроить ежедневный `pg_dump` для `ctx-postgres` (RPO <= 24h; при необходимости WAL-архивация).
- Мониторить `GET /healthz` и `GET /api/v1/health` (проверяет PG и OpenViking).

---

## 3. Фаза 1: Роли и выдача токенов (`/team`)

| Роль | Права | Владелец |
|---|---|---|
| `admin` | Управление `/team`, утверждение `L2/L3` чекпоинтов, `spec approve`, `proposal approve/reject`, настройка источников | Тимлид / Архитектор |
| `reviewer` | Утверждение `CHECKPOINT 1/2`, ревью спецификаций и предложений, ответы на вопросы | Старшие разработчики / Мейнтейнеры |
| `developer` | Задачи, worktree, `ctx agent`, публикация предложений, переписка | Разработчики |

### Выдача и отзыв доступа
В `/team` (`internal/api/team_page.go:322`) генерируется одноразовая команда подключения:
```bash
curl -fsSL https://ctx.company.internal/install.sh | sh && \
  printf '%s\n' '<ONE_TIME_TOKEN>' | ~/.local/bin/ctx setup --url https://ctx.company.internal --token-stdin
```
- Токен передаётся через `stdin`, не попадает в `ps aux` и показывается в `/team` один раз.
- Отзыв токена в `/team` сразу блокирует Web UI cookie, `ctx daemon` и агентские сессии.

---

## 4. Фаза 2: Онбординг разработчика (3 минуты)

1. **Установка и привязка (команда из `/team`):**
   - скачивает `ctx` и проверяет SHA-256 по `checksums.txt`;
   - устанавливает `~/.local/bin/ctx` и симлинки `harnessd`, `harness-hook`;
   - регистрирует `ctx daemon` (`launchd` на macOS, `systemd --user` на Linux);
   - подключает навык `ctx` в `~/.gemini/config/skills/ctx`, `~/.codex/skills/ctx`, `~/.pi-go/skills/ctx`;
   - создаёт профиль `~/.ctx/config.yaml`.
2. **Проверка окружения:**
   ```bash
   ctx doctor
   ```
   Проверяет доступность `CTX Hub`, токен, сокет `ctx daemon`, `git` и отсутствие конфликтующих legacy-алиасов MCP.
3. **Вход в Web UI:**
   - открыть `https://ctx.company.internal/inbox` и ввести токен (сохраняется в `httpOnly` cookie);
   - при желании включить Desktop Push.

---

## 5. Фаза 3: Подключение репозиториев (Brownfield Onboarding)

Выполняется **один раз на репозиторий** тимлидом или мейнтейнером — чтобы агенты стартовали не вслепую и не по мёртвым диаграммам в Confluence, а по живой карте кода:

1. В корне репозитория:
   ```bash
   ctx init
   ```
   Создаёт хуки `.agents/hooks.json`, `.codex/hooks.json` и выводит `discovery_state`.
2. Для существующего репозитория (`discovery_state == needs_discovery`):
   - запустить `agy` / `codex` / `pi-go` в репозитории;
   - `ctx agent brief` переведёт агента на `step-00-brownfield-discover.md`;
   - агент выполнит read-only `ctx agent discover --dir .` и подготовит:
     1. черновик `openspec/architecture.yaml` (исполняемая C4-модель: контейнеры, компоненты и C3-границы),
     2. компактный `AGENTS.md` (<= 150 строк: команды проверок, жёсткие правила, legacy-ловушки — без «информационного тумана»),
     3. sharded baseline-спеки в `openspec/specs/`;
   - опубликует результат на `CHECKPOINT` (`/pages/{id}`) — ревью по смыслу, без «синдрома кнопки „Да“»;
   - после утверждения -- коммит в `main` и `ctx repo sync` (обновляет `/architecture`, индексирует спеки в `CTX Hub` и `OpenViking`).
3. Остальным разработчикам достаточно выполнить `git pull` -- хуки, `AGENTS.md` и `openspec/` уже в репозитории.

---

## 6. Фаза 4: Поэтапный rollout (4 недели)

| Неделя | Этап | Критерий готовности |
|---|---|---|
| **Неделя 1** | **Пилот (1-2 человека, 1 репо)** | Поднят `CTX Hub`, выполнен `ctx init` + `step-00-brownfield-discover.md`, закрыты 2-3 задачи через Full SDD, проверены `ctx daemon` и уведомления. |
| **Неделя 2** | **Ядро команды (3-5 человек)** | Команда подключена через `/team` -> `install.sh`, проверены параллельные worktree (`agent-mail-addressing`, `task_subscriptions`), назначены `maintainers`. |
| **Неделя 3** | **Корпоративные источники** | Настроена синхронизация Git-репозиториев и (при необходимости) Confluence в `OpenViking`, проверен векторный поиск (`Cmd+K`). |
| **Неделя 4** | **Стандарт команды** | `ctx agent arch check` (исполняемый C4 из `openspec/architecture.yaml`) и `ctx agent spec validate` добавлены в CI (GitHub Actions / GitLab CI) как обязательные механические ворота на PR. |

---

## 7. Обновление версий

1. При новом релизе (например, `v0.2.0` -> `v0.3.0`):
   - CI собирает `ctx-*` и `checksums.txt`, обновляет `CTX_DOWNLOADS_DIR` и образ `ctx-serve`;
   - `ctx-serve` при старте применяет миграции PostgreSQL 17 (`goose`).
2. Разработчики обновляют клиент одной командой:
   ```bash
   ctx upgrade
   ```
   Команда скачивает бинарник с `<CONTROL_PLANE_URL>/downloads`, проверяет SHA-256 и перезапускает `ctx daemon`.

---

## 8. Пробелы, которые нужно закрыть до массового rollout

По аудиту кодовой базы `v0.2.0`:

1. **Самовосстановление `ctx-openviking` (`1c91f3e9`):** после `SIGKILL` RocksDB может оставить stale lock или битый индекс; нужен Auto-Heal Watchdog и асинхронная публикация в OpenViking через River, чтобы не блокировать утверждение предложений.
2. **Самовосстановление `ctx daemon` и `ctx doctor --fix` (`3ff95eb9`):** автоматический перезапуск/починка демона одной командой без ручной работы с `launchctl`.
3. **Автосборка `dist/` для `/downloads`:** добавить `make release-downloads VERSION=v0.2.0` для кросс-компиляции `darwin/{arm64,amd64}`, `linux/{amd64,arm64}` и генерации `checksums.txt` в `CTX_DOWNLOADS_DIR`.
4. **Контроль версии клиента на сервере:** отдавать `X-Ctx-Min-Version` или предупреждать в `ctx agent brief` при сильном отставании `ctx` от `ctx-serve`.

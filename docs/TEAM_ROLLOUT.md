# Глубокий Blueprint внедрения CTX в команде

- **Кому и когда это нужно:** командам, где несколько разработчиков и AI-агентов параллельно работают с одним репозиторием и устали заново объяснять контекст, договорённости и спецификации в каждой сессии.
- **Подключение за 1 минуту:** инфраструктура поднимается один раз в общем контуре, а разработчик ставит только один бинарник `ctx` -- без Docker, Go, Python и локальной БД.
- **Контекст перед стартом:** если сначала хочется разобраться в идее и базовых сущностях, прочитайте [Зачем нужен CTX и основные концепции](./why-ctx-and-concepts.md).

## 1. Целевая топология развёртывания

Вся командная инфраструктура состоит из **одного централизованного контура (`CTX Hub`)** и **тонких локальных клиентов (`ctx` + `ctx daemon`)** на машинах разработчиков. Разработчикам не нужны Docker, PostgreSQL, Go или Python.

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

### Ключевые инварианты контура
- **PostgreSQL 17 — единственный источник истины.** `ctx-openviking` — перестраиваемый поисковый/семантический индекс; потеря или сбой RocksDB в OpenViking не приводит к потере данных.
- **Один бинарник на разработчика (`ctx`).** Включает CLI, `ctx daemon`, `ctx hook`, inline TUI и встроенный навык `.agents/skills/ctx`.
- **Fail-closed безопасность.** Секреты и PII блокируются до попадания в `OpenViking` и `llm-proxy`; токены не попадают в `ps`/`history` (передача через `--token-stdin`).

---

## 2. Фаза 0: Подготовка инфраструктуры (DevOps / Тимлид, 1–2 часа)

### 2.1. Сеть, TLS и домены
1. Выделить внутренний DNS: `https://ctx.<company>.internal`.
2. Терминировать TLS на корпоративном Ingress / Nginx / Caddy:
   - **Обязательно для SSE (`/api/v1/events/stream`):** отключить буферизацию (`proxy_buffering off;`, `X-Accel-Buffering: no;`) и увеличить `proxy_read_timeout 3600s;`, иначе `CTX Daemon` и Web UI будут постоянно переподключаться.
   - Ограничить доступ по корпоративному VPN / IP ACL.
   - Прокидывать `X-Forwarded-Proto: https` и `X-Forwarded-Host`, чтобы `/install.sh` и `/team` генерировали правильные `https://` ссылки.

### 2.2. Сборка и раздача релизных бинарников (два канала: Self-Hosted `/downloads` и GitHub Releases)

Система поддерживает два равноправных канала доставки бинарников (`ctx-darwin-arm64`, `ctx-darwin-amd64`, `ctx-linux-amd64`, `ctx-linux-arm64`, `checksums.txt`, `install.sh`):

#### Канал A — GitHub Releases (рекомендуется для быстрого старта и распределённых команд)
1. При пуше тега `v*` (например, `git push origin v0.2.0`) GitHub Actions workflow (`.github/workflows/release.yml`):
   - кросс-компилирует `ctx` и `ctx-serve` под `darwin/{arm64,amd64}` и `linux/{amd64,arm64}` с `-ldflags="-s -w -X main.Version=${GITHUB_REF_NAME}"`;
   - генерирует `checksums.txt` (`sha256sum`);
   - прикладывает `scripts/install.sh` и все бинарники к GitHub Release.
2. Разработчик ставит клиент **одной командой без доступа к внутреннему серверу**:
   ```bash
   curl -fsSL https://github.com/<owner>/sdd-harness/releases/latest/download/install.sh | sh
   ```
   (или конкретную версию: `CTX_VERSION=v0.2.0 curl -fsSL .../install.sh | sh`).
3. Для приватных GitHub-репозиториев: передача `GITHUB_TOKEN` (или установка через `gh release download v0.2.0`).

#### Канал B — Self-Hosted `/downloads` (для закрытых корпоративных контуров без интернета)
В `cmd/ctx-serve/downloads.go` уже реализованы `/install.sh`, `/downloads/{file}` и проверка `checksums.txt`:
1. Положить те же артефакты (`ctx-*` + `checksums.txt`) в каталог `CTX_DOWNLOADS_DIR=/var/lib/ctx/downloads` (можно скачивать зеркалом из GitHub Releases или собирать в локальном CI).
2. Разработчики ставят и обновляются напрямую с `https://ctx.company.internal/install.sh` и `ctx upgrade` (без выхода в интернет).

### 2.3. Секреты и бэкапы
- Хранить `CONTROL_PLANE_BOOTSTRAP_TOKEN`, `POSTGRES_PASSWORD`, `LLM_API_KEY`, `CONFLUENCE_PAT` в корпоративном Vault / Docker Secrets (не в git).
- Настроить ежедневный `pg_dump` для `ctx-postgres` (RPO <= 24h; при необходимости WAL-архивация).
- Настроить внешний мониторинг `GET /healthz` и `GET /api/v1/health` (проверяет PG + OpenViking).

---

## 3. Фаза 1: Роли, доступ и выдача токенов (`/team`)

| Роль | Что может делать | Типичный владелец |
|---|---|---|
| `admin` | Управление `/team`, утверждение `L2/L3` чекпоинтов, `spec approve`, `proposal approve/reject`, настройка источников | Тимлид / Архитектор |
| `reviewer` | Утверждение `CHECKPOINT 1/2`, ревью спецификаций и предложений, ответы на вопросы | Старшие разработчики / Мейнтейнеры |
| `developer` | Работа с задачами, worktrees, `ctx agent`, публикация предложений, переписка | Разработчики команды |

### Процесс выдачи доступа (без утечек в историю терминала)
В `/team` (`internal/api/team_page.go:322`) уже генерируется одноразовая команда онбординга:
```bash
curl -fsSL https://ctx.company.internal/install.sh | sh && \
  printf '%s\n' '<ONE_TIME_TOKEN>' | ~/.local/bin/ctx setup --url https://ctx.company.internal --token-stdin
```
- **Почему это безопасно:** токен передаётся через `stdin`, не виден в `ps aux`, а в `/team` показывается ровно один раз при создании участника.
- **Ротация / отзыв:** при уходе сотрудника администратор отзывает токен в `/team` — мгновенно блокируются и Web UI cookie, и `ctx daemon`, и все агентские сессии.

---

## 4. Фаза 2: Онбординг разработчика (3 минуты)

1. **Установка и привязка (1 команда из `/team`):**
   - скачивается бинарник `ctx` с проверкой SHA-256 (`checksums.txt`);
   - ставится в `~/.local/bin/ctx` + симлинки `harnessd` / `harness-hook`;
   - регистрируется фоновый `ctx daemon` (`launchd` на macOS / `systemd --user` на Linux);
   - подключаются навыки `ctx` в `~/.gemini/config/skills/ctx`, `~/.codex/skills/ctx`, `~/.pi-go/skills/ctx`;
   - создаётся профиль в `~/.ctx/config.yaml`.
2. **Самопроверка:**
   ```bash
   ctx doctor
   ```
   Проверяет: доступность `CTX Hub`, валидность токена, живой сокет `ctx daemon`, наличие `git`, отсутствие конфликтующих legacy-алиасов MCP.
3. **Вход в Web UI:**
   - открыть `https://ctx.company.internal/inbox`, ввести токен -> сохраняется в `httpOnly` cookie;
   - включить Desktop Push в колокольчике (по желанию).

---

## 5. Фаза 3: Подключение репозиториев (Brownfield Onboarding)

Делается **один раз на репозиторий** (тимлидом или мейнтейнером):

1. В корне репозитория:
   ```bash
   ctx init
   ```
   Создаёт переносимые хуки (`.agents/hooks.json`, `.codex/hooks.json`) и сразу выводит `discovery_state`.
2. Если репозиторий существующий (`discovery_state == needs_discovery`):
   - запустить `agy` / `codex` / `pi-go` в этом репозитории;
   - `ctx agent brief` автоматически направит агента на `step-00-brownfield-discover.md`;
   - агент выполнит read-only `ctx agent discover --dir .`, соберёт:
     1. черновик `openspec/architecture.yaml` (C4-контейнеры/компоненты и C3-границы),
     2. компактный micro-block `AGENTS.md` (<= 150 строк: команды проверок, инварианты, legacy-ловушки),
     3. sharded baseline-спеки в `openspec/specs/`;
   - опубликует всё на `CHECKPOINT` (`/pages/{id}`);
   - после утверждения тимлидом — коммит в `main` + `ctx repo sync` (обновляет `/architecture` и индексирует спеки в `CTX Hub` и `OpenViking`).
3. Остальные разработчики просто делают `git pull` — хуки, `AGENTS.md` и `openspec/` уже в репозитории.

---

## 6. Фаза 4: Поэтапный Rollout в команде (4 недели)

| Неделя | Этап | Цель и критерий успеха |
|---|---|---|
| **Неделя 1** | **Пилот (1–2 человека, 1 репо)** | Поднять `CTX Hub`, пройти `ctx init` + `step-00-brownfield-discover.md`, закрыть 2–3 реальные задачи через Full SDD, проверить `ctx daemon` и уведомления. |
| **Неделя 2** | **Ядро команды (3–5 человек)** | Подключить остальных через `/team` -> `install.sh`, протестировать параллельные worktree (`agent-mail-addressing`, `task_subscriptions`), настроить `maintainers` по областям кода. |
| **Неделя 3** | **Корпоративные источники** | Подключить синхронизацию Git-репозиториев и (при необходимости) Confluence/корпоративных источников в `OpenViking`, проверить `⌘K` векторный поиск. |
| **Неделя 4** | **Стандарт команды** | Включить `ctx agent arch check` и `ctx agent spec validate` в CI (GitHub Actions / GitLab CI) как обязательные гейты на PR. |

---

## 7. Жизненный цикл обновлений в команде

1. При выходе нового релиза (например, `v0.2.0` -> `v0.3.0`):
   - CI собирает артефакты `ctx-*` + `checksums.txt` и обновляет `CTX_DOWNLOADS_DIR` и образ `ctx-serve`.
   - `ctx-serve` при старте автоматически применяет миграции PostgreSQL 17 (`goose`).
2. Разработчики обновляются одной командой:
   ```bash
   ctx upgrade
   ```
   (скачивает новый бинарник с `<CONTROL_PLANE_URL>/downloads`, проверяет SHA-256, перезапускает `ctx daemon`).

---

## 8. Реальные пробелы, которые стоит закрыть до массового rollout

На основе аудита текущей кодовой базы (`v0.2.0`):

1. **Самовосстановление `ctx-openviking` (`1c91f3e9`):** сейчас при резком `SIGKILL` RocksDB может оставить stale lock/битый индекс; нужен Auto-Heal Watchdog + асинхронная публикация в OpenViking через River (чтобы утверждение предложений не подвисало).
2. **Самовосстановление `ctx daemon` и `ctx doctor --fix` (`3ff95eb9`):** чтобы разработчик при отвале демона не лез в `launchctl`, а чинил всё одной командой `ctx doctor --fix`.
3. **Авто-сборка `dist/` для `/downloads` в CI/Makefile:** добавить единый `make release-downloads VERSION=v0.2.0`, который кросс-компилирует `darwin/arm64`, `darwin/amd64`, `linux/amd64`, `linux/arm64` + `checksums.txt` прямо в `CTX_DOWNLOADS_DIR`.
4. **Проверка версии клиента на сервере:** отдавать `X-Ctx-Min-Version` или предупреждать в `ctx agent brief`, если локальный `ctx` сильно отстал от `ctx-serve`.

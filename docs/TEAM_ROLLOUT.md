# Внедрение CTX в команде

Внедрять агентную дисциплину «с понедельника приказом сверху» бесполезно — команда просто начнёт её обходить. CTX сделан так, чтобы входить мягко: **один статический Go-бинарник `ctx-serve`** на сервере команды и **один `ctx`** на ноутбуке разработчика (без Docker, Python, Node.js и локальной БД).

---

## 1. Как это устроено физически

```mermaid
flowchart LR
    subgraph Dev["Ноутбук разработчика (macOS / Linux / Windows)"]
        IDE["agy / codex / pi-go"] --> Hook["ctx hook (<25ms)"]
        Hook --> Daemon["ctx daemon (launchd / systemd)"]
        CLI["ctx / ctx agent"] --> Daemon
    end

    subgraph Hub["Командный контур (HTTPS + Internal Net)"]
        LB["Ingress / Nginx (TLS + SSE)"] --> Serve["ctx-serve (:8080)"]
        Serve --> PG["ctx-postgres (PG 17 + River)"]
        Serve --> OV["ctx-openviking (:1933)"]
        OV --> Proxy["ctx-llm-proxy (:4000)"]
        Serve --> DL["/downloads (ctx-* + checksums.txt)"]
    end

    Daemon <-->|"HTTPS + SSE + Bearer"| LB
    CLI <-->|"HTTPS + Bearer"| LB
    IDE -.->|"Web UI (Cookie + CSRF)"| LB
```

**Три жёстких правила контура:**
- **PostgreSQL 17 — единственный источник истины.** `ctx-openviking` — перестраиваемый поисковый индекс; даже полный сброс RocksDB не теряет ни спеки, ни треды, ни историю решений.
- **Исполняемый C4 вместо мёртвых диаграмм в Confluence.** Карта C1/C2/C3 живёт в `openspec/architecture.yaml`, а `ctx agent arch check` проверяет её механически.
- **Fail-closed безопасность.** Ворота рубят секреты и PII до отправки в `OpenViking` и `llm-proxy`; CLI читает токены через `--token-stdin`, поэтому они не светятся в `ps` или истории shell.

---

## 2. Сервер команды за 30 минут (DevOps / Тимлид)

### 2.1. Сеть и обратный прокси
Выделите внутренний домен `https://ctx.<company>.internal` за корпоративным Nginx / Caddy / Ingress и проверьте три вещи:
1. **SSE без буферизации** на `/api/v1/events/stream`: `proxy_buffering off;`, `X-Accel-Buffering: no;`, `proxy_read_timeout 3600s;` — иначе `ctx daemon` и Web UI будут рвать живую ленту.
2. **Заголовки прокси:** `X-Forwarded-Proto: https` и `X-Forwarded-Host` (нужны для корректных ссылок в `/install.sh` и `/team`).
3. **Периметр:** доступ только по VPN / корпоративному IP ACL; секреты (`CONTROL_PLANE_BOOTSTRAP_TOKEN`, `POSTGRES_PASSWORD`, `LLM_API_KEY`) в Vault / Docker Secrets; ежедневный `pg_dump` + мониторинг `GET /healthz` и `GET /api/v1/health`.

### 2.2. Как раздавать бинарник `ctx` разработчикам

| Сценарий | Канал доставки | Команда для разработчика |
| :--- | :--- | :--- |
| **Есть доступ к GitHub** | GitHub Releases (`v0.2.1+`) | `curl -fsSL https://semyenov.github.io/sdd-harness/install.sh \| sh` |
| **Windows (PowerShell)** | GitHub Releases | `irm https://semyenov.github.io/sdd-harness/install.ps1 \| iex` |
| **Закрытый контур (air-gapped)** | Self-hosted `ctx-serve` (`/downloads`) | `curl -fsSL https://ctx.company.internal/install.sh \| sh` |

Для закрытого контура достаточно положить `ctx-*` и `checksums.txt` в `CTX_DOWNLOADS_DIR=/var/lib/ctx/downloads` — `ctx-serve` сам раздаст `/install.sh`, бинарники и контрольные суммы, а `ctx upgrade` будет обновлять клиентов внутри сети.

---

## 3. Роли и онбординг разработчика за 60 секунд

| Роль | Что может | Кому выдавать |
| :--- | :--- | :--- |
| `admin` | Управление `/team`, утверждение `L2/L3`, `spec approve`, настройка внешних источников | Тимлид / Архитектор |
| `reviewer` | Утверждение `CHECKPOINT 1/2`, ревью спек и `/proposals`, ответы агентам | Старшие инженеры / Мейнтейнеры |
| `developer` | Задачи, `git worktree`, `ctx agent`, публикация предложений, переписка | Вся команда |

В `/team` тимлид нажимает «Создать участника» — интерфейс выдаёт одноразовую команду (токен показывается один раз и идёт через `stdin`):

```bash
curl -fsSL https://ctx.company.internal/install.sh | sh && \
  printf '%s\n' '<ONE_TIME_TOKEN>' | ~/.local/bin/ctx setup --url https://ctx.company.internal --token-stdin
ctx doctor --fix
```

Что делает скрипт автоматически:
- скачивает `ctx` с проверкой `SHA-256` в `~/.local/bin/ctx`;
- сохраняет рабочую сессию в `~/.config/ctx/credentials.json` (`0600`), а runtime и сокет демона — в `~/.ctx/`;
- поднимает фоновый `ctx daemon` (`launchd` на macOS, `systemd --user` на Linux);
- подключает встроенный навык `ctx` и MCP-сервер для `agy`, `Codex` и `pi-go`.

Отзыв токена в `/team` мгновенно обрубает Web UI cookie, `ctx daemon` и все агентские сессии.

---

## 4. Первичное подключение репозитория (Brownfield, один раз)

Тимлид или мейнтейнер запускает это один раз, чтобы агенты стартовали по живой карте кода, а не вслепую:

```bash
ctx init --arch
ctx agent discover --dir .
```

Go-сканер `ctx agent discover` без LLM снимает стек, модули, БД/миграции, тесты и CI, после чего агент собирает:
- исполняемую C4-модель в `openspec/architecture.yaml`;
- компактный `AGENTS.md` (`<= 150` строк — только жёсткие правила и нестандартные команды, без «информационного тумана»);
- базовые спеки ключевых модулей на `CHECKPOINT`.

---

## 5. Плавный rollout за 4 недели (без сопротивления команды)

| Неделя | Фокус | Что включаем | Критерий успеха |
| :--- | :--- | :--- | :--- |
| **Неделя 1. Тихий пилот** | 1 репозиторий, 2–3 инженера | `ctx setup`, `ctx init --arch`, `ctx agent discover`, режим `One-Shot` на обычных задачах | `ctx doctor` зелёный у пилотной группы; агенты перестали переспрашивать базовый стек |
| **Неделя 2. Контракт на сложном** | Фичи на 2+ модуля | `Full SDD` (`CHECKPOINT 1` с SHA-256), ревью в `/inbox` и `/proposals` | Ни одного «уплывшего» плана; тимлид ревьюит смысл, а не опечатки |
| **Неделя 3. Параллелизм** | Вся команда | Изоляция в `git worktree`, адресация `From/To`, подписки `task_subscriptions`, `/timeline` | 3–5 задач идут одновременно без перезаписи чужих файлов и ручного пересказа |
| **Неделя 4. Механические ворота** | CI и внешние знания | `ctx agent arch check` и `ctx agent spec validate` в CI; триггерный сбор решений из Confluence / OWA / А-Чат в `/proposals` | Архитектура держится проверками, а не промптами; смена модели не обнуляет память |

---

## 6. Чего НЕ делать в первую неделю (антипаттерны)

- **Не гоняйте `Full SDD` на правки в 5–15 строк.** Для мелких фиксов есть `One-Shot` — иначе команда возненавидит «бумажную волокиту» в первый же день.
- **Не заливайте весь Confluence или чаты сырьём в `OpenViking`.** Это гарантированный «информационный туман» и риск утечки PII. Пропускайте внешние знания только через `/proposals` и утверждение человеком.
- **Не раздувайте `AGENTS.md`.** Всё, что длиннее 150 строк, модель начинает игнорировать; структуру кода держите в `openspec/architecture.yaml`, а детали подтягивайте точечно через `ctx agent pack`.
- **Не выдавайте локальным агентам прямые токены от внешних систем (Confluence, OWA, А-Чат).** Все интеграции должны жить в `ctx-serve` за маскированием PII и аудитом.

---

## 7. Дальше

- [Локальный запуск](./quickstart-and-demo.md) — поднять стек локально и прогнать 5-актное демо за 10 минут.
- [Философия и концепты](./why-ctx-and-concepts.md) — зачем всё это нужно и на каких компромиссах собрано.
- [Безопасность](./security-and-resilience.md) — модель угроз, fail-closed ворота и аудит.

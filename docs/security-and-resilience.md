# Безопасность и отказоустойчивость CTX

Навигация: [Обзор](./README.md) | [Пример задачи](./walkthrough.md) | [Архитектура](./architecture.md) | **Безопасность** | [Процесс и почта](./workflow-and-collaboration.md) | [Контекст и навигация](./context-and-knowledge.md) | [Старт и демо](./quickstart-and-demo.md) | [Презентация](./ctx-team-presentation.md)

---

> [!IMPORTANT]
> **Почему механические ворота, а не "попросить в промпте":**
> - Промпты не держат границы: prompt injection из тикета или комментария в коде легко перебивает текстовые запреты, а ручной `Approve` на каждый шаг быстро включает "синдром кнопки Да".
> - В CTX рутина (`L0`) идет автономно под детерминированными проверками: локальный `ctx hook` срабатывает быстрее `<25 ms`, сканер секретов работает в режиме fail-closed, а границы C3-модулей проверяет исполняемый C4 (`ctx agent arch check`).
> - Человек включается только на развилках (`L1-L3`) и подписывает значимые решения по SHA-256. Подробнее: [Философия и концепты CTX](./why-ctx-and-concepts.md).

CTX считает ИИ-агента **недоверенным исполнителем**: prompt injection из тикета, веб-страницы или комментария в коде легко перебивает правила «на честном слове» и толкает модель обойти фазу SDD, слить секреты или утвердить собственное изменение. Поэтому безопасность в `ctx` и `ctx-serve` держится на эшелонированной механике: `<25 ms` ворота политик, fail-closed сканер секретов, подпись человеческих решений по SHA-256 / Ed25519 и предсказуемые режимы деградации.

---

## 1. Границы доверия (Trust Boundaries)

Вместо запретов в промпте в системе проведены четыре жёсткие границы доверия плюс изолированный локальный контур корпоративной переписки:

```mermaid
flowchart LR
  subgraph B1["Граница 1: Недоверенный агент"]
    AGT["Агент (agy / codex / pi-go)"]
  end
  subgraph B2["Граница 2: Локальный шлюз политик"]
    GATE["ctx hook + CTX Daemon (Unix 0600, CEL, AuditSpool)"]
  end
  subgraph B3["Граница 3: Серверный Governance"]
    HUB["CTX Hub (Auth, CSRF, gitleaks, PII, CAS / Ed25519)"]
  end
  subgraph B4["Граница 4: Утвержденная память"]
    MEM["PostgreSQL 17 + OpenViking (viking://resources/)"]
  end
  VAULT["Локальный контур OWA / A-Chat (только на станции)"] -.-> GATE
  AGT --> GATE
  GATE --> HUB
  HUB --> MEM
```

Жёсткие правила на стыках границ:
- **Граница 1 -> 2 (Агент -> Локальный шлюз):** агент ограничен подкомандами `ctx agent ...` без интерактивного TTY и без `curl`; каждый вызов инструмента проходит через `ctx hook` -> `CTX Daemon` по Unix-сокету `0600`.
- **Граница 2 -> 3 (Локальный шлюз -> CTX Hub):** клиент шлет токен из `credentials.json` строго на origin-matched сервер; в аудит-батчах (`audit.v1`), SSE (`recovery.v1`) и сигналах `WakeSignal` ходят **только** идентификаторы, пути, хэши и вердикты -- никогда сырые промпты, секреты или PII.
- **Граница 3 -> 4 (CTX Hub -> Утвержденная память):** агенты не имеют прямого доступа на запись в `viking://resources/`. Глобальный chi-middleware вырезает любые входящие заголовки `X-OpenViking-*`, MCP-эндпоинт `/mcp` явно пробрасывает `WithActorIdentity` для изоляции скоупа актора, а `identityRoundTripper` принудительно выставляет роль `user` для обычных запросов; системная запись разрешена только изнутри сервера через `WithSystemPublisher` после `gitleaks/v8`, PII-редакции (включая заголовки коннекторов и санитизацию PAT в `/api/v1/sources`) и подтверждения человека по SHA-256.
- **Изолированный локальный контур (`exchange-owa`, `achat-express`):** работает строго локально на станции разработчика; сырые письма и корпоративные чаты никогда не уходят напрямую в общий контекст `CTX Hub` или OpenViking.

---

## 2. Матрица угроз (Threat Model -- 12 верифицированных векторов)

| # | Угроза | Механизм защиты | Слой и код ответа (HTTP / Hook) |
|---|---|---|---|
| 1 | **Prompt injection** (агент пытается вызвать `ctx approve`, `curl` или редактировать код в `PhaseSpec`) | Разделение CLI (`ctx agent ...`), CEL allowlist в `PolicyEngine`, запрет интерактивного TTY и сетевых утилит, серверная проверка роли и фазы | `CTX Daemon` (`DecisionDeny`) / `CTX Hub` (`403 Forbidden`) |
| 2 | **Самоутверждение агента и обход RBAC** (попытка закрыть `/pages/{id}`, `/reviews/{id}`, `proposal/spec approve`, `/repos/register` или `/adrs/{id}/approve`) | Человеческая cookie-сессия `sdd_session` + `csrf_token`, RBAC-проверка `RoleAdmin` на governance-эндпоинтах (включая `/repos/register` и `/adrs/{id}/approve`), чекбокс `confirm_l3` для L3, браузерный WebCrypto **Ed25519** в `IndexedDB` вне доступа агента | `CTX Hub` (`401 Unauthorized` / `403 Forbidden`) |
| 3 | **Утечка секретов и PII** (ключи, PAT в `/api/v1/sources`, ПДн в задачах, почте, заголовках коннекторов, Stop-gate аудите или окружении дочерних процессов) | Fail-closed сканер `gitleaks/v8 v8.30.1` + PII-редакция до записи и публикации (включая заголовки коннекторов), санитизация PAT в ответах `/api/v1/sources`, санитизация аудита Stop-gate, OOM-лимиты буферов; `sanitizedChildEnv` вырезает `*_TOKEN`, `*_SECRET`, `*_API_KEY`, `*_PASSWORD`, `*_PRIVATE_KEY`, `*_PAT`, `AUTHORIZATION` | `CTX Hub` (`422 Unprocessable Entity`) / `CTX Daemon` (`DecisionDeny`) |
| 4 | **Path, symlink и URI traversal** (выход за пределы worktree, подмена `credentials.json` или `harness-hook` симлинком) | Проверка границ worktree в CEL и `policy_paths.go` с `EvalSymlinks`, `os.OpenRoot(dir)` при расчете diff неотслеживаемых файлов, `os.Lstat` отклоняет симлинки для `credentials.json`, строгая валидация `viking://` URI и зарезервированных URL-сегментов | `CTX Daemon` (`DecisionDeny`) / `CTX Hub` (`400` / `422`) |
| 5 | **Shell и Git injection** (подстановка флагов `--upload-pack`, метасимволы, `$(...)`, редиректы, `git add -A`, `git push`) | Quote-aware fail-closed парсер shell в `internal/harness/policy_shell.go` (`isPureCtxAgentCommand`, `isReadOnlyShellCommand`, `splitReadOnlyShellSegments`); нативный `git` через `os/exec` с явными срезами аргументов, `--literal-pathspecs` и `--` | `CTX Daemon` (`DecisionDeny`) / `internal/gitops` (error) |
| 6 | **TOCTOU-гонки** (изменение контента между просмотром и кликом; одновременный merge или правка файла) | SQL CAS по `content_sha256` (`SELECT ... FOR UPDATE`), `gofrs/flock v0.13.2` на `<git-common-dir>/sdd-merge.lock`, `CheckAndClaimWorktreeLease` (`<1 ms`) и `CheckFileOverlapConflict` (`<0.1 ms`) | `CTX Hub` (`409 Conflict`) / `CTX Daemon` (`DecisionDeny`) |
| 7 | **Спам агентов, пинг-понг и wake-штормы** | Серверные квоты `20` mail/h и `10` consult/h, `MaxConsultHops = 2`, запрет циклов и self-consult, `MaxPeerConsultTurns = 4`; локальный `WakeRouter` с `expirable.LRU(2048)`, rate limit `3s`, max `4` параллельных wake | `CTX Hub` (`429`, `422`, `409`) / `WakeRouter` (coalesce / drop) |
| 8 | **Дрейф спецификаций и архитектуры** (код уходит от OpenSpec, нарушает C3-границы или чужой контракт) | `Stop Gates` (проверка OpenSpec в `spec` и `.harness/checks.json` в `implement`), исполняемый C4 (`ctx agent arch check`: `44` пакета, `stdlib_only`), контроль `DRIFT` на `/architecture` | `CTX Daemon` (`DecisionDeny` на `Stop`) / `/architecture` (`DRIFT`) |
| 9 | **Нарушение `restricted` ACL и existence oracle** (перебор UUID задач и страниц решений) | Аутентификация выполняется до чтения из БД на `/pages/{id}` и `/reviews/{id}`; строгие SQL-фильтры `audience` (`team` / `restricted`) на сообщениях, страницах и аудите | `CTX Hub` (`401` / login redirect / `404 Not Found`) |
| 10 | **Подмена бинарника или Host-инъекция в канале поставки** (`ctx upgrade` / `/install.sh` / GitHub Releases) | Allowlist допустимых `Host`-заголовков при рендеринге `/install.sh`, поддержка Windows `.exe`, fail-closed проверка SHA-256 по `checksums.txt` в `/downloads` и GitHub Releases (лимит манифеста `1 MiB`, бинарника `200 MiB`) с атомарной заменой `temp -> rename` | `CTX Hub` (`400` / host allowlist) / `ctx upgrade` / `/install.sh` (abort, non-zero exit) |
| 11 | **Спуфинг заголовков OpenViking и обход скоупа MCP** (подмена `X-OpenViking-*` от клиента или чтение чужого проекта через `/mcp`) | Глобальный chi-middleware удаляет любые входящие `X-OpenViking-*`; `/mcp` принудительно передает `WithActorIdentity`, `identityRoundTripper` задает роль `user`, системная запись разрешена только через `WithSystemPublisher` | `CTX Hub` (header strip / `403 Forbidden`) |
| 12 | **Подделка, гонки и коллизии аудит-лога / демона** (повтор `event_id` с измененным телом, подмена `producer_id`, двойной запуск `ctx daemon`) | Таблица `audit_producers` привязывает `producer_id` к `actor_id`; уникальный индекс `(producer_id, event_id)`; RFC 8785 canonical JSON + SHA-256 `payload_hash`; строгий `ValidateAuditV1Ack`; одноэкземплярный `flock` на сокете `ctx daemon`, синхронизация `AuditSpool` и клонирование `*SessionBinding` в `SessionsSnapshot` | `CTX Hub` (`409 Conflict` / `403` / `422`) / `CTX Daemon` (single-instance lock) |

### Fail-closed shell-политика и модули `internal/harness` ([ADR-0003](./adr/ADR-0003-harness-policy-modularization-and-session-boundary.md))

Локальный перехватчик политик в `internal/harness/` декомпозирован на изолированные модули с бюджетом `<25 ms` и строгим режимом fail-closed:

- **`internal/harness/policy.go`** -- оркестратор `PolicyEngine`, набор `DefaultCELRules`, `Evaluate` и `EvaluateProductionWriteGuard`.
- **`internal/harness/policy_shell.go`** -- детерминированный quote-aware разбор shell-команд в фазах `spec` и `review`:
  - `isPureCtxAgentCommand`: пропускает строго одиночный вызов `ctx agent ...` без склейки (`&&`, `||`, `;`, `|`), перенаправлений (`>`, `<`), subshell `(...)`, ANSI-C quoting `$'...'` и командных подстановок (`$(...)`, `` `...` ``) вне одинарных кавычек.
  - `isReadOnlyShellCommand` и `splitReadOnlyShellSegments`: quote-aware разбиение команды на сегменты верхнего уровня, отклонение незакрытых кавычек, подстановок команд, входных перенаправлений `<`, фонового запуска `&` и любых выходных перенаправлений кроме явного белого списка (`2>&1`, `>/dev/null`, `2>/dev/null` на границах токенов), после чего каждый сегмент токенизируется (`tokenizeReadOnlySegment`) и проверяется по read-only allowlist.
- **`internal/harness/policy_paths.go`** -- нормализация путей с проверкой симлинков (`resolveInsideWorktree`) и классификация инструментов (`isWriteTool`, `isReadOnlyTool`, `isSensitiveFile`).
- **`internal/harness/engine_presence.go`** -- учет активности сессий, троттлинг продления lease (`15s`) и `128`-элементный LRU `peerPresence`.
- **`internal/harness/engine_sessions.go`** -- поиск корня сессии `findNearestSessionRoot` с жесткой остановкой на границе `.git` worktree, что исключает утечку родительской сессии из каталогов-предков (например, `$HOME/.ctx`).

---

## 3. Криптографическое утверждение, транспорт и аудит

### Аутентификация, хранение токенов и очистка окружения

- **Токены акторов:** 256-битный CSPRNG в формате `"sdd_" + 64 hex`; в PostgreSQL (`actors.token_hash`) сервер хранит только SHA-256 хэш токена.
- **Веб-сессия:** cookie `sdd_session` (`HttpOnly`, `SameSite=Lax`, `Secure` при HTTPS, TTL `12h`) + `csrf_token`, проверяемый сравнением за константное время.
- **Безопасный онбординг (`--token-stdin`):** команды `ctx auth login` и `ctx setup` поддерживают передачу Bearer-токена через `--token-stdin` (лимит `64 KiB`), чтобы токен не попадал в историю shell и список процессов (`ps`).
- **Локальный файл `credentials.json`:** `~/.config/ctx/credentials.json` (`0700` каталог / `0600` файл), атомарная запись через временный файл + `fsync`, отказ при обнаружении симлинка (`os.Lstat`), отправка токена строго по совпадению origin. Fallback на `.env` разрешен строго для loopback-адресов (`127.0.0.1` / `localhost`).
- **Очистка окружения дочерних процессов:** при пробуждении сессии агента `WakeRouter` строит окружение через `sanitizedChildEnv`, удаляя все переменные по шаблонам `*_TOKEN`, `*_SECRET`, `*_API_KEY`, `*_PASSWORD`, `*_PRIVATE_KEY`, `*_PAT` и `AUTHORIZATION`.

### Сравнение механизмов подписи: `/pages/{id}` против `/reviews/{id}`

| Свойство | Страница решения `/pages/{id}` | Страница криптографического ревью `/reviews/{id}` |
|---|---|---|
| **Назначение** | Вопросы, `checkpoint`, `proposal_approve`, `spec_approve`, `signoff` | Формальная приемка/возврат ревизии задачи и снимка изменений |
| **Проверка личности** | Браузерная cookie `sdd_session` + `csrf_token` (`RoleAdmin` для `proposal_approve` / `spec_approve`, обязательный чекбокс `confirm_l3` для L3) | Браузерная ключевая пара WebCrypto **Ed25519** в `IndexedDB`, сверяемая сервером по `WORKFLOW_REVIEWER_KEYS` (`RoleAdmin`) |
| **Привязка к содержимому** | SQL CAS по `content_sha256` внутри транзакции `SELECT ... FOR UPDATE` | Доменно-разделенные payload-форматы `v1`/`v2` со снимком `snapshot` SHA-256, ревизией и `HashReviewAnnotations` |
| **Защита от TOCTOU и подмены** | Любое изменение текста страницы возвращает `409 Conflict` | Несовпадение подписи, публичного ключа или хэша аннотаций отклоняется сервером |

Конкретный пример ответа сервера при попытке подписать устаревшую ревизию страницы `/pages/{id}` (срабатывает SQL CAS по `content_sha256`):

```http
HTTP/1.1 409 Conflict
Content-Type: application/json
Cache-Control: no-store

{
  "error": "conflict",
  "detail": "Содержимое страницы изменилось с момента открытия (content_sha256 mismatch). Обновите страницу и проверьте новую ревизию перед подтверждением."
}
```

Пример отказа fail-closed сканера секретов `gitleaks/v8` при попытке записать утечку в задачу, сообщение или предложение:

```http
HTTP/1.1 422 Unprocessable Entity
Content-Type: application/json
Cache-Control: no-store

{
  "error": "secret_detected",
  "detail": "Запись заблокирована: обнаружен потенциальный секрет (fail-closed). Удалите чувствительные данные и повторите запрос."
}
```

### HTTP-заголовки безопасности и точный CSP

Сервер отдает все SSR-страницы (см. `internal/api/action_pages.go`) с жестким набором заголовков без внешних CDN и встраивания в фреймы:

```http
Content-Security-Policy: default-src 'none'; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'; connect-src 'self'; img-src 'none'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'
X-Content-Type-Options: nosniff
X-Frame-Options: DENY
Referrer-Policy: no-referrer
Cache-Control: no-store
```

Строгий CSP Web UI запрещает inline-атрибуты `style=` в шаблонах и небезопасные внешние `http://` источники, а также блокирует загрузку любых сторонних скриптов, шрифтов, картинок и запросы на внешние домены (`default-src 'none'`, `connect-src 'self'`, `img-src 'none'`). Для браузерных маршрутов сервер рендерит ошибки (`404`, `403`, `500`) как единые HTML-страницы с теми же заголовками безопасности, а эндпоинты `/api/...` всегда отдают машиночитаемый JSON.

### Права файловой системы и двухфазный `AuditSpool`

| Локальный артефакт | Права (`chmod`) | Гарантия |
|---|---|---|
| `~/.config/sdd-harness/`, каталог spool и `markers/` | `0700` | Доступ строго владельцу ОС |
| `credentials.json`, Unix-сокет демона, файлы spool и `markers/` | `0600` | Исключено чтение и запись соседними пользователями |

Двухфазная запись в `internal/harness/audit_spool.go` не теряет аудит даже при падении процесса, перезагрузке ноутбука или обрыве сети:

```mermaid
sequenceDiagram
  participant D as "CTX Daemon"
  participant FS as "AuditSpool (0700/0600)"
  participant H as "CTX Hub (/api/v1/audit/batch)"
  D->>FS: 1. WritePendingMarker (CreateTemp -> Chmod 0600 -> Write -> Sync -> Rename -> syncDir)
  D->>D: 2. Allow/Deny hook & tool execution
  D->>FS: 3. ResolvePendingMarker (RFC 8785 canonical JSON + SHA-256 payload_hash)
  D->>H: 4. Flush batch (max 20 events, <= 4 MiB, backoff 2s -> 30s)
  H-->>D: 5. audit.v1 ACK (producer_id, event_id, payload_hash)
  D->>FS: 6. ValidateAuditV1Ack -> unlink spooled file
```

Гарантии надёжности `AuditSpool`:
- Демон удаляет локальный файл (`unlink`) **только** после того, как `ValidateAuditV1Ack` подтвердит каждое событие в батче.
- Если в каталоге `markers/` нашлись поврежденные или невалидные файлы, демон выставляет `globalBlocked` (fail-closed) и блокирует новые мутирующие действия до разбора инцидента.

### Конвейер подписи `/reviews/{id}` (WebCrypto Ed25519)

Для формальной приемки задач браузер ревьюера генерирует неэкспортируемую ключевую пару **Ed25519** через WebCrypto API и хранит приватный ключ в `IndexedDB` (вне файловой системы и вне доступа локального агента). Сервер знает только публичные ключи ревьюеров из конфигурации `WORKFLOW_REVIEWER_KEYS` (`RoleAdmin`):

```text
Браузер ревьюера (/reviews/{id}?snapshot=<sha256>)
  1. Проверка cookie sdd_session + csrf_token до чтения задачи (без existence oracle)
  2. Сборка доменно-разделенного payload (v1 / v2):
     - task_id, revision, operation (approve / accept / return)
     - snapshot (64-hex SHA-256)
     - HashReviewAnnotations (криптографический хэш построчных комментариев)
  3. Подпись WebCrypto Ed25519 (приватный ключ не покидает IndexedDB)
  4. Серверная верификация подписи против WORKFLOW_REVIEWER_KEYS + RoleAdmin
```

### Изоляция OpenViking и безопасность канала поставки

Контур памяти и доставка двух статических Go-бинарников (`ctx` + `ctx-serve`) закрыты двумя независимыми проверками:

1. **Защита от спуфинга ролей OpenViking:**
   ```text
   Входящий HTTP-запрос
     -> глобальный chi-middleware: вырезает все заголовки X-OpenViking-*
     -> обычный путь чтения: identityRoundTripper принудительно выставляет роль user
     -> доверенная публикация: только внутренний контекст WithSystemPublisher (River / approve)
   ```
2. **Fail-closed проверка бинарников (`ctx upgrade`, `/install.sh` и GitHub Releases):**
   ```text
   GET /downloads/checksums.txt или checksums.txt из GitHub Releases (строгий лимит <= 1 MiB)
     -> GET /downloads/<binary> или релизный артефакт (строгий лимит <= 200 MiB)
     -> локальный расчет SHA-256 и сверка с checksums.txt
     -> несовпадение: немедленный abort (non-zero exit), текущий бинарник не тронут
     -> совпадение: chmod + атомарная замена temp -> rename
   ```

### Безопасность Git и неуправляемые каталоги

CTX вызывает нативный бинарник `git` строго через `os/exec` без shell-интерполяции:
- **Защита от инъекции флагов и симлинков:** все пути идут с `--literal-pathspecs` и разделителем `--`; для diff неотслеживаемых файлов код открывает каталог через `os.OpenRoot(dir)` и не пускает симлинки за пределы worktree.
- **Исключение гонок блокировок:** все read-only команды идут с `--no-optional-locks` и `GIT_OPTIONAL_LOCKS=0`; слияния держит файловая блокировка `gofrs/flock v0.13.2` на `<git-common-dir>/sdd-merge.lock`. Восстановительная команда `ctx doctor --fix` удаляет исключительно 0-байтный `.git/index.lock` старше `10m`.
- **Поведение в неуправляемых каталогах (`$HOME`, сторонние проекты):**
  - Если `session.json` нет, демон автоматически переводит сессию в read-only режим `PhaseReview`.
  - Если в каталоге без `openspec/` случайно лежит `session.json` в `PhaseSpec`, обработчик `Stop` возвращает `DecisionAllow` с причиной `unmanaged_workspace`, чтобы агент не зациклился.

---

## 4. Матрица отказов и деградации (7 сценариев)

| # | Сценарий сбоя | Режим (Fail-Open / Fail-Closed) | Гарантия сохранности | Восстановление |
|---|---|---|---|---|
| 1 | **Недоступен `CTX Hub`** (при работающем `ctx daemon`) / **упал сам `ctx daemon`** | При сбое Hub локальный контур продолжает работу (`PreToolUse` zero-network, кэш `.ctx/materials/` read-only); при падении локального `ctx daemon` мутирующие хуки работают **Fail-Closed** | Политики CEL активны, все события буферизуются на диске в `AuditSpool` без потерь | Автоматический SSE reconnect (`500ms -> 15s`, jitter `0.2`) и довыгрузка spool (`2s -> 30s`); при падении демона -- перезапуск `LaunchAgent`/`systemd` |
| 2 | **Недоступен PostgreSQL 17** | **Fail-Closed** для всех API, SSR, MCP и governance-мутаций (`503`); River-воркеры приостанавливаются | Полная сохранность ACID-состояния, отсутствие частичных записей или неподтвержденных переходов | Автоматическое восстановление пула `pgx/v5` (`MaxConns=32`, `MinConns=4`) и перезапуск отложенных River-задач |
| 3 | **Недоступен OpenViking** или ответ `409 path_busy` | Чтение (`ContextPack`): **Fail-Open** деградация в PostgreSQL FTS (`SemanticUsed=false`). Запись: `409 path_busy` ретраится до `10` раз (не открывает circuit breaker); при `3` сбоях подряд срабатывает `gobreaker` | Канонические тексты и хэши уже зафиксированы в PG (`blobs`, `materials`, `publication_intents`) | `gobreaker` выходит из cooldown через `15s` (`1` half-open probe); River reconciliation-воркер допубликовывает отложенные URI |
| 4 | **`AuditSpool` переполнен, поврежден `markers/` или есть незакрытые маркеры** | **Fail-Closed** (`globalBlocked` при коррупции `markers/`; блокировка новых мутирующих инструментов) | Ни одно мутирующее действие агента не выполняется в обход аудита | Диагностика через `ctx doctor`, восстановление связи с Hub и подтвержденная выгрузка через `ValidateAuditV1Ack` |
| 5 | **Зависший `.git/index.lock`** | Read-only операции **Fail-Open** за счет `--no-optional-locks` и `GIT_OPTIONAL_LOCKS=0`; слияния сериализуются через `gofrs/flock` (`<git-common-dir>/sdd-merge.lock`) | Исключено повреждение индекса Git и гонка параллельных слияний | `ctx doctor --fix` удаляет строго 0-байтный `index.lock` старше `10m` |
| 6 | **Неуправляемый каталог** (`$HOME` или папка без `openspec/`) | Без `session.json` -- fallback в `PhaseReview` (read-only); при случайном `session.json` в `PhaseSpec` без `openspec/` Stop-хук возвращает `DecisionAllow` (`unmanaged_workspace`) | Агент не получает прав на случайную запись и не застревает в бесконечном Stop-цикле | Штатная работа начинается после входа в worktree задачи с OpenSpec |
| 7 | **Потеря heartbeat агента** (зависшая или завершенная сессия) | Автоматическое истечение аренды по TTL (удаленный `120s`, локальный `30m` idle / `2h` busy); `/agents` помечает сессию как `stale` через `5m` | Worktree и задачи не остаются заблокированными навечно | Повторный запуск агента или команда `ctx agent lease` перехватывает истекший lease |

---

## 5. Операционные лимиты, Backoff, Circuit Breaker и LRU

| Подсистема | Параметр | Верифицированное значение |
|---|---|---|
| **CTX Daemon SSE** | Экспоненциальный backoff (`backoff/v5 v5.0.3`) | `500ms -> 15s`, jitter `0.2`, максимальный размер фрейма `2 MiB` |
| **AuditSpool Flush** | Интервал повтора и лимиты батча | `2s -> 30s`, размер батча `20` событий, серверный предел тела `4 MiB` |
| **WakeRouter** | Дедупликация и ограничение конкурентности | `seenSeq` и `lastWake` в `expirable.LRU(2048)` (`golang-lru/v2 v2.0.7`), rate limit `3s`, max `4` параллельных wake |
| **OpenViking Client** | Таймауты запросов | Health `1s`, read `2s`, write `30s` |
| **OpenViking Resilience** | Retry `409 path_busy` и `gobreaker/v2 v2.4.0` | `409`: до `10` попыток (`150ms -> 2s`, не триггерит breaker); breaker: `3` сбоя подряд -> `15s` cooldown -> `1` half-open probe |
| **PostgreSQL 17 Pool** | Настройки `pgx/v5 v5.13.0` в `ctx-serve` | `DB_MAX_CONNS = 32`, `DB_MIN_CONNS = 4`, `MaxConnIdleTime = 5m` |
| **ContextPack Builder** | Таймауты и бюджеты сборки | `semanticTimeout = 1800ms`, `tierLookupTimeout = 400ms`, `DefaultLimit = 8` (`MaxLimit = 16`), `DefaultMaxBytes = 120 KiB` (`MaxAllowedBytes = 400 KiB`) |
| **Leases & Presence** | Сроки жизни аренд и присутствия | Удаленный TTL `120s` (`[15s..600s]`), heartbeat `20s`, локальный TTL `30m` (idle) / `2h` (busy), `peerPresenceTTL = 10m` (max `128` записей), stale на `/agents` = `5m` |
| **Mail & Consult Quotas** | Защита от спама и циклов | `20` mail/h, `10` consult/h (`429`), `MaxConsultHops = 2` (`422`), цикл / self-consult (`422`), `MaxPeerConsultTurns = 4` (`409`) |
| **Confluence DC Client** | Пагинация и retry/backoff | Лимит `maxPaginationRequests = 1000`, `defaultMaxRetries = 3` (`200ms -> 5s`), криптостойкий `crypto/rand` джиттер в `[0.5, 1.0]` (`Retry-After` поддерживается) |
| **Binary Upgrade** | Лимиты проверки артефактов | `checksums.txt <= 1 MiB`, бинарник `<= 200 MiB`, allowlist `Host` в `/install.sh`, fail-closed SHA-256 |

### Диагностика кодов отказа квот и анти-циклов

| Код ответа | Условие срабатывания | Операционное действие |
|---|---|---|
| `429 Too Many Requests` | Превышен лимит `20` писем/час или `10` консультаций/час от агента | Дождаться сброса скользящего окна; при ложном шторме проверить промпт или цикл в задаче |
| `422 Unprocessable Entity` | Превышен `MaxConsultHops = 2`, обнаружен цикл делегирования, self-consult или сработал `gitleaks/v8` | Эскалировать вопрос человеку на `/pages/{id}` вместо цепочки агентов; при `secret_detected` очистить текст |
| `409 Conflict` | Устаревший `content_sha256` на `/pages/{id}`, коллизия `(producer_id, event_id)` с другим `payload_hash` или достигнут лимит `MaxPeerConsultTurns = 4` | Перечитать актуальную ревизию страницы или перевести peer-обсуждение на решение человека |
| `403 Forbidden` | Попытка вызова governance-действия агентом, нехватка `RoleAdmin` или неверный `csrf_token` | Подтвердить действие из браузера администратора с активной cookie-сессией `sdd_session` |
| `503 Service Unavailable` | Потеряна связь с PostgreSQL 17 (режим fail-closed) | Проверить состояние `postgres:17` и пул `pgx/v5`; локальный `ctx daemon` продолжит буферизовать аудит |

---

Далее: [Архитектура](./architecture.md) | [Процесс и почта](./workflow-and-collaboration.md) | [Старт и демо](./quickstart-and-demo.md)

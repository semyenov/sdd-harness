# Design: doctor-consumer-repos-and-parallel-checks

## 1. Архитектурный контекст и C3-границы

Изменение локализовано в пакете `internal/ctxclient` (C3-компонент `ctxclient` в `openspec/architecture.yaml`) и покрывается тестами в `internal/ctxclient` и `cmd/ctx` (C3-компонент `cmd-ctx`).

- Новые импорты между C3-компонентами не вводятся; новые внешние зависимости в `go.mod` не добавляются.
- Wire-протокол `internal/hookwire`, Huma v2 REST API, MCP-контракты и схема PostgreSQL 17 не изменяются.
- Контракт структур `DoctorOptions`, `DoctorReport` и `DoctorCheck` (включая имена проверок и JSON-поля) полностью сохраняет обратную совместимость.
- Граница OpenViking AGPL-3.0 остается явной и неизменной: `ctx doctor` обращается исключительно к read-only HTTP-эндпоинту `GET /api/v1/openviking/status` в `ctx-serve` через `ctxclient.Client` и никогда не взаимодействует с `viking://resources/` напрямую.

## 2. Корневая причина проблем

1. `checkBinaryFreshness(ctx, dir, exePath)` (`internal/ctxclient/doctor.go:466-529`) вызывает `git -C <dir> log -1 --format=%ct` для любого git-репозитория и сравнивает `ModTime` бинарника `ctx` и `harnessd` с этим коммитом. В consumer-репозиториях, где исходников `ctx` нет, каждый свежий коммит прикладного кода приводит к ложному `WARN` и нерелевантной подсказке `выполните make reload-cp && make install-local`.
2. `RunDoctor(ctx, opts)` (`internal/ctxclient/doctor.go:61-156`) последовательно выполняет все сетевые, сокетные, git и файловые проверки, а также дважды запускает `git` (в `checkBinaryFreshness` и `checkWorktreeHooks`) и дважды вызывает `ResolveTokenWithSource` (в `checkControlPlaneAuth` и перед `checkOpenVikingObserver`).

## 3. Проектное решение

### 3.1. Определение корня репозитория и репозитория исходников `ctx`

В `internal/ctxclient/doctor.go` выделяются две чистые вспомогательные функции:

1. `resolveGitToplevel(ctx context.Context, dir string) (string, bool)`:
   - Выполняет `exec.CommandContext` с таймаутом 2 секунды и явным срезом аргументов `["git", "-C", dir, "rev-parse", "--show-toplevel"]`.
   - При успехе и непустом выводе возвращает очищенный путь к корню репозитория и `true`; при ошибке (не git-каталог, недоступный путь, отмененный контекст) возвращает `("", false)`.
   - Результат переиспользуется обеими проверками `binaries` и `hooks`, сокращая число подпроцессов `git`.
2. `isCTXSourceRepo(repoRoot string) bool`:
   - Проверяет, что `<repoRoot>/go.mod` существует как обычный файл и читает его с ограничением размера (например, до 64 KiB через `io.LimitReader`).
   - Разбирает `go.mod` построчно: пропускает пустые строки и комментарии `//`, находит первую директиву `module` (токен `module`, за которым идет пробел или табуляция), отбрасывает хвостовой комментарий `//...` и возможные кавычки вокруг пути модуля.
   - Убеждается, что путь модуля строго равен `"github.com/sdd-harness/sdd-harness"` (строки `require` и комментарии не совпадают).
   - Убеждается, что `<repoRoot>/cmd/ctx/main.go` существует и является обычным файлом (`!info.IsDir()`).

Матрица поведения `checkBinaryFreshnessWithRoot(ctx, gitRoot, isGitRepo, exePath)`:

| Условие каталога `dir` | Вызов `git log` | Статус `binaries` | Сообщение / `Hint` |
| --- | --- | --- | --- |
| Не git-репозиторий (`!isGitRepo`) | Нет | `ok` | `пропущено (каталог не является git-репозиторием или не содержит коммитов)`, `Hint` пуст |
| Consumer git-репозиторий (`isGitRepo && !isCTXSourceRepo(gitRoot)`) | Нет | `ok` | `пропущено (consumer-репозиторий; проверка свежести mtime применяется только к репозиторию исходников ctx)`, `Hint` пуст |
| Репозиторий исходников `ctx` без коммитов | Да (ошибка `git log -1`) | `ok` | `пропущено (каталог не является git-репозиторием или не содержит коммитов)`, `Hint` пуст |
| Репозиторий исходников `ctx`, `ctx` и `harnessd` свежие | Да (`git -C <gitRoot> log -1 --format=%ct`) | `ok` | `бинарник <name> актуален относительно HEAD (<RFC3339>)`, `Hint` пуст |
| Репозиторий исходников `ctx`, `ctx` или `harnessd` старше `HEAD` | Да | `warn` | `бинарники старше последнего коммита: ...`, `Hint: выполните make reload-cp && make install-local` |
| Репозиторий исходников `ctx`, `os.Stat(resolvedExe)` вернул ошибку | Да | `warn` | `не удалось проверить бинарник ...`, `Hint: выполните make reload-cp && make install-local` |

### 3.2. Граф параллельного выполнения проверок в `RunDoctor`

Независимые проверки запускаются параллельно через `sync.WaitGroup`, а зависимые проверки выполняются немедленно по готовности своих предусловий:

```mermaid
flowchart LR
    Start["RunDoctor(ctx, opts)"] --> HubGroup["Hub-ветка"]
    Start --> Harnessd["harnessd (Unix health RPC)"]
    Start --> HooksIPC["hooks_ipc (dry-run IPC)"]
    Start --> GitGroup["Git-ветка (resolveGitToplevel)"]
    Start --> AuditSpool["audit_spool (read-only FS)"]
    Start --> MCPConfig["mcp_config (legacy aliases)"]

    HubGroup --> CP["control_plane (GET /health)"]
    HubGroup --> Auth["auth (GET /api/v1/me)"]
    CP --> Backup["postgres_backup (in-memory)"]
    CP --> ObsGate{"cp != fail && auth != fail && actor != nil"}
    Auth --> ObsGate
    ObsGate -->|"yes"| Observer["openviking_observer (GET /api/v1/openviking/status)"]

    GitGroup --> Binaries["binaries (checkBinaryFreshnessWithRoot)"]
    GitGroup --> Hooks["hooks (checkWorktreeHooksWithRoot)"]

    Backup --> Assemble["Детерминированная сборка DoctorReport.Checks"]
    ObsGate -->|"no"| Assemble
    Observer --> Assemble
    Harnessd --> Assemble
    HooksIPC --> Assemble
    Binaries --> Assemble
    Hooks --> Assemble
    AuditSpool --> Assemble
    MCPConfig --> Assemble
```

Ключевые инварианты реализации параллельного выполнения:

1. **Владение данными и отсутствие гонок**:
   - Каждая горутина записывает результат исключительно в собственные выделенные локальные переменные (слоты) функции `RunDoctor`. Ни один общий срез или `map` не мутируется из горутин.
   - Для каждого HTTP-вызова (`control_plane`, `auth`, `openviking_observer`) создается изолированный `ctxclient.Client` со своим `http.Client{Timeout: 3 * time.Second}` и дочерним контекстом `context.WithTimeout(ctx, 3*time.Second)`.
   - Функция `checkControlPlaneAuth` дополнительно возвращает разрешенный токен в локальную переменную `RunDoctor` (внутренняя сигнатура, не экспортируемая в `DoctorReport`), чтобы `checkOpenVikingObserver` использовал его напрямую без повторного чтения `credentials.json` или `.env`.
2. **Оптимальный критический путь**:
   - Внутри Hub-ветки `control_plane` и `auth` запускаются параллельно через локальный `hubWG`; как только обе завершились, сразу же (не дожидаясь завершения `harnessd`, `hooks_ipc`, `git` или ФС) при выполнении условия `cpCheck.Status != DoctorStatusFail && authCheck.Status != DoctorStatusFail && actor != nil && resolvedToken != ""` запускается `checkOpenVikingObserver`.
   - Критический путь сокращается с суммы всех проверок до `max(max(T_health, T_auth) + T_observer, T_harnessd, T_hooks_ipc, T_git_checks, T_audit_spool, T_mcp_config)`.
3. **Детерминированный порядок `DoctorReport.Checks`**:
   - После `outerWG.Wait()` срез `report.Checks` собирается строго последовательно в каноническом порядке:
     1. `control_plane`
     2. `postgres_backup` (если `hasBackup`)
     3. `auth`
     4. `openviking_observer` (если `hasObserver`)
     5. `harnessd`
     6. `binaries`
     7. `hooks`
     8. `hooks_ipc`
     9. `audit_spool`
     10. `mcp_config` (если `hasMCP`)
   - Затем заполняются `report.TokenSource`, `report.Actor` и вычисляется `report.OK` (`false`, если хотя бы одна проверка имеет `Status == DoctorStatusFail`).

## 4. Границы безопасности и поведение при ошибках

- **Защита секретов**: сырой токен из `checkControlPlaneAuth` никогда не сохраняется в `DoctorReport`, `DoctorCheck.Summary` или `DoctorCheck.Hint` и не логируется; `BaseURL` маскируется через `RedactURL`; сетевые ошибки санитизируются через `SanitizeNetworkError`.
- **Поведение при отмене/таймауте `ctx`**: все блокирующие вызовы (`http.Client` с `NewRequestWithContext`, `net.Dialer.DialContext`, `exec.CommandContext`) получают дочерний контекст от `ctx`. При отмене `ctx` все горутины завершаются без утечек, а недоступные проверки возвращают детерминированные статусы (`fail`/`warn` согласно контракту каждой проверки).
- **Строгий read-only режим**: `RunDoctor` не создает файлы и каталоги ни в `stateDir` (`audit_spool`), ни в `dir`.
- **Неизвестное/поврежденное состояние репозитория**: отсутствие, нечитаемость или некорректный синтаксис `go.mod`, а также отсутствие `cmd/ctx/main.go` безопасно трактуются как `isCTXSourceRepo == false` без паники и без ложных `WARN`.

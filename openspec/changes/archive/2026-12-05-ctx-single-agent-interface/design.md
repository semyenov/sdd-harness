# Проектирование: Единый интерфейс агента через CLI ctx

## Архитектура

### 1. Безопасное авторазрешение локального токена (`internal/ctxclient/token.go`)

Функция `ResolveLocalToken(baseURL, explicitToken, searchDir string) string`:
1. Если `explicitToken != ""` -> вернуть `explicitToken`.
2. Если `CONTROL_PLANE_TOKEN` или `AGENT_CONTROL_PLANE_TOKEN` заданы в окружении -> вернуть их.
3. Проверить `isLoopbackURL(baseURL)` через `net/url` + `net.ParseIP` (`localhost`, `127.0.0.1`, `::1`). Если URL не loopback -> вернуть `""` (никогда не отправлять локальный `.env`-токен на удаленный сервер).
4. Искать `deploy/docker/.env`, поднимаясь от `searchDir` (или `os.Getwd()`) и от каталога исполняемого файла `os.Executable()` (с учетом `EvalSymlinks`), извлекая значение `AGENT_CONTROL_PLANE_TOKEN` или `CONTROL_PLANE_TOKEN` без логирования и без записи в `UserConfig`.

### 2. Единый read-only брифинг (`internal/ctxclient/brief.go` + `cmd/ctx/main.go`)

`ctxclient.BuildBrief(ctx, client, worktreeDir string) (*BriefSummary, error)`:
- Собирает в единую структуру `BriefSummary`:
  - `WorktreeRoot`, `Branch`, `DirtyCount` (через нативный `git`);
  - `Phase`, `SpecSlug`, `SpecApproved`, `SpecSHA256Short`, `SpecDrifted`, `LocalSpecDrifted` (из `.context/session.json` без раскрытия `SessionID`/`ActorID` и токенов, плюс `openspec.ChangeSpecBundle`);
  - `ActiveChanges` (имя, `DoneTasks`, `TotalTasks`, число ошибок валидации);
  - `LinkedWorktrees` (связанные worktree с веткой, фазой, активным изменением и `done/total`);
  - `Materials` (список имен `.md`-файлов в `.context/materials/`);
  - `SkillStep` и `NextStep` (детерминированно из состояния worktree);
  - `ControlPlane` (`URL`, `Reachable`, `Status`, `PostgresOK`, `OpenVikingOK`, `Error` с таймаутом `<= 2s`).
- Команда `ctx brief [--dir .] [--json]` выводит компактный человекочитаемый брифинг или JSON.

### 3. Новые подкоманды `cmd/ctx/main.go`

- `ctx pack <query> [--spec <slug>] [--limit 8] [--max-bytes 65536] [--full] [--json]` -> `Client.BuildContextPack` (`POST /api/v1/context/pack`).
- `ctx spec get <slug> [--json]` -> `Client.GetSpec` (`GET /api/v1/specs/{slug}`).
- `ctx proposal create --kind <note|decision|spec_delta> --title "..." --body "..." [--spec-id ...] [--json]` -> `Client.CreateProposal` (`POST /api/v1/proposals`).
- `ctx check [--dir .] [--json]` -> `harness.LoadChecksPlan` + `harness.RunChecks`, возвращая ненулевой код при провале любого шага.

### 4. Подсказки `harnessd` и пошаговый навык `.agents/skills/sdd-harness/`

- В `internal/harness/engine.go` (`buildGuidanceBlock`): строка `MCP tools: ...` заменяется на `CLI (ctx): ctx brief | ctx start | ctx spec (get|validate|repin|archive) | ctx worktree (phase|sync) | ctx search | ctx pack | ctx proposal (list|create) | ctx check | ctx sync.` (в пределах `<= 1800` байт).
- Все файлы `.agents/skills/sdd-harness/{SKILL.md,step-01..step-05}` переводятся на `ctx` как единый интерфейс: `ctx brief` вместо цепочки `git`+`curl`, `ctx pack`/`ctx search`/`ctx spec get` вместо MCP, `ctx proposal create` вместо `sdd_propose_note`, `ctx check` для проверок, `ctx spec archive` + `ctx sync` + `ctx worktree sync` при финализации.

## Стратегия верификации

- Модульные тесты `internal/ctxclient` (loopback vs remote token resolution, `BuildBrief`) и `cmd/ctx/main_test.go` (`ctx brief`, `ctx pack`, `ctx spec get`, `ctx proposal create`, `ctx check`).
- Обновление и прогон тестов `internal/harness/harness_test.go`.
- Полный прогон `make check`, `go test -race -count=1 ./cmd/harness-hook/...` и живой smoke-тест `ctx brief` / `ctx pack` / `ctx spec get` / `ctx sync` без переменных окружения.

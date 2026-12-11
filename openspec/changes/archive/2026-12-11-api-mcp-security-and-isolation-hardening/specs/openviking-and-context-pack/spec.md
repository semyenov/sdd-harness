# Delta Spec: openviking-and-context-pack

## ADDED Requirements

### Requirement: Принудительная передача OpenViking Actor Identity на `/mcp` и проверка Provenance в `BatchPutResources`

HTTP-обработчик `/mcp` в `internal/api/server.go` MUST прикреплять к контексту запроса `openviking.WithActorIdentity(mCtx, "default", actor.ID, "user")` до передачи управления в `mcpHandler.ServeHTTP`, чтобы все обращения инструментов MCP к OpenViking проходили через ACL проверенного пользователя с пониженной ролью `user`.
Метод `openviking.Client.BatchPutResources` (`internal/openviking/batch.go`) MUST при включенном `c.enforceProvenance` проверять provenance каждого элемента батча через `ValidateWriteProvenance(it.URI, prov)` (извлекая `WriteProvenance` / `*WriteProvenance` из `it.Meta["provenance"]`, аналогично `PutResource`) строго до отправки первого HTTP-запроса (`Mkdir` или `BatchWrite`), завершаясь fail-closed ошибкой `ErrInvalidProvenance` или `ErrUntrustedWriteBlocked` при нарушении.

#### Scenario: Вызов MCP-инструмента передает X-OpenViking-User и X-OpenViking-Role: user
- **GIVEN** аутентифицированный актор `dev-1` обращается к `/mcp` с валидным Bearer-токеном
- **WHEN** вызывается MCP-инструмент `sdd_search_context` или `sdd_get_context_pack`, обращающийся к OpenViking
- **THEN** исходящий запрос к OpenViking содержит заголовки `X-OpenViking-User: dev-1` и `X-OpenViking-Role: user`

#### Scenario: BatchPutResources с EnforceProvenance=true блокирует unendorsed untrusted_external до HTTP-вызова
- **GIVEN** клиент `openviking.Client` с `EnforceProvenance: true`, подключенный к тестовому HTTP-серверу
- **WHEN** вызывается `BatchPutResources` с батчем, содержащим ресурс `IntegrityLevel: "untrusted_external"` и `Endorsed: false`
- **THEN** вызов возвращает ошибку, оборачивающую `ErrUntrustedWriteBlocked`, и на HTTP-сервер OpenViking не отправляется ни одного запроса

### Requirement: Изоляция скоупа `ProjectID` и `RepoName` в MCP-инструментах `sdd_list_adrs` и `sdd_get_adr`

Инструмент `sdd_list_adrs` (`internal/mcp/server.go`) MUST применять `effectiveRepoID(ctx, in.RepoName)` (с учетом заголовка `X-CTX-Repo-ID`) к полю `ADRFilter.RepoName` совместно с очищенным `in.ProjectID`.
Инструмент `sdd_get_adr` (`internal/mcp/server.go`) MUST разрешать `projectID := strings.TrimSpace(in.ProjectID)` и `repoName := effectiveRepoID(ctx, in.RepoName)`:
- При получении по `in.ID` (`repo.GetADR`) инструмент MUST проверять соответствие `rec.ProjectID` (если `projectID != ""`) и `rec.RepoName` (если `repoName != ""`), возвращая `store.ErrNotFound` при выходе за пределы скоупа без раскрытия факта существования чужого ADR.
- При получении по источнику (`repo.GetADRBySource`) инструмент MUST передавать разрешенные `projectID` и `repoName`.

#### Scenario: sdd_list_adrs учитывает заголовок X-CTX-Repo-ID через effectiveRepoID
- **GIVEN** в хранилище есть ADR для `org/repo-a` и `org/repo-b` в проекте `proj-1`
- **WHEN** клиент вызывает `sdd_list_adrs` с `project_id: "proj-1"`, пустым `repo_name` и заголовком `X-CTX-Repo-ID: org/repo-a`
- **THEN** возвращаются только ADR репозитория `org/repo-a`

#### Scenario: sdd_get_adr отклоняет доступ по UUID к ADR из чужого проекта или репозитория
- **GIVEN** существующий ADR с `ID = adr-b` в `project_id = "proj-b"`, `repo_name = "org/repo-b"`
- **WHEN** клиент вызывает `sdd_get_adr` с `id = adr-b` и `project_id = "proj-a"` или с заголовком `X-CTX-Repo-ID: org/repo-a`
- **THEN** инструмент возвращает ошибку `store.ErrNotFound` и не раскрывает содержимое `adr-b`

### Requirement: Строгая изоляция `ContextPack` для спеков, `combinedPinnedURIs` и C4 L1 `ArchitectureOverview`

В `internal/contextpack`:
- `resolveTaskAndSpec` (`pack_stages.go`) MUST NOT выполнять fallback на глобальный `GetSpecBySlug`, когда задан непустой `repoName`: при ошибке `GetSpecByRepoSlug(ctx, repoName, slug)` поле `Response.Spec` MUST оставаться `nil`.
- `Assemble` (`pack.go`) MUST разрешать `combinedPinnedURIs` (как точные совпадения URI, так и префиксные совпадения каталогов) строго по отфильтрованной карте `byURI` (скоупированной по `ProjectID` и `RepoName`), а не по глобальной `allByURI`.
- `buildC4L1ArchitectureOverview` (`pack_arch_l1.go`) MUST принимать `projectID` наряду с `repoName` и при непустом `projectID` MUST включать в обзор и в множество соседних репозиториев только репозитории данного проекта (`rec.ProjectID == projectID` или префикс `repo_id` `<projectID>/`).

#### Scenario: Отсутствие fallback на чужую спеку при заданном RepoName
- **GIVEN** спецификация `auth` существует только в репозитории `org/repo-b`, но отсутствует в `org/repo-a`
- **WHEN** вызывается `contextpack.Assemble` с `RepoName: "org/repo-a"` и `SpecSlug: "auth"`
- **THEN** `Response.Spec` равен `nil` и спецификация из `org/repo-b` не попадает в ответ

#### Scenario: combinedPinnedURIs не обходит изоляцию ProjectID и RepoName
- **GIVEN** активные материалы в `project-a` (`viking://resources/projects/project-a/repos/org/a/doc.md`) и `project-b` (`viking://resources/projects/project-b/repos/org/b/doc.md`)
- **WHEN** вызывается `contextpack.Assemble` с `ProjectID: "project-a"` и `PinnedURIs: ["viking://resources/", "viking://resources/projects/project-b/repos/org/b/doc.md"]`
- **THEN** в `Response.Materials` попадают только материалы `project-a`, а материалы `project-b` исключаются

#### Scenario: C4 L1 ArchitectureOverview фильтруется по ProjectID
- **GIVEN** в хранилище зарегистрированы репозитории `alpha/svc-1` (`ProjectID: "alpha"`) и `beta/svc-2` (`ProjectID: "beta"`)
- **WHEN** вызывается `contextpack.Assemble` с `ProjectID: "alpha"` и пустым `RepoName`
- **THEN** `Response.ArchitectureOverview` содержит `alpha/svc-1` и не содержит `beta/svc-2`

### Requirement: UTF-8-безопасная обрезка и освобождение degraded BM25-хитов от косинусного порога `0.35`

Функция `ApplyLayeredBudget` (`internal/contextpack/layered_budget.go`) при обрезке `ArchitectureOverview` до `budgets.L0` и функция `summarizeForBM25` (`internal/openviking/bm25_fallback.go`) при обрезке до `maxBM25SummaryBytes` MUST выполнять обрезку строго по границам UTF-8 рун (`utf8.RuneStart`), гарантируя `utf8.ValidString == true` и соблюдение лимита байт.
Метод `BM25Index.Search` (`internal/openviking/bm25_fallback.go`) MUST NOT применять косинусный порог `opts.ScoreThreshold` к оценкам Okapi BM25 (отбрасываются только документы с `score <= 0`), а `contextpack.Assemble` (`internal/contextpack/pack.go`) и `contextpack.HybridSearch` (`internal/contextpack/search.go`) MUST NOT отфильтровывать хиты с `h.Degraded == true` по косинусному порогу `scoreThreshold` (`0.35`), сохраняя фильтрацию по `scoreThreshold` для недеградированных семантических хитов (`!h.Degraded`).

#### Scenario: Обрезка кириллического текста в ApplyLayeredBudget и summarizeForBM25 сохраняет валидный UTF-8
- **GIVEN** многобайтовая кириллическая строка `ArchitectureOverview` длиной больше `budgets.L0` и кириллический Markdown длиной больше `maxBM25SummaryBytes`
- **WHEN** выполняются `ApplyLayeredBudget` и `summarizeForBM25`
- **THEN** обе функции возвращают валидные UTF-8 строки (`utf8.ValidString == true`), длина которых в байтах не превышает соответствующий лимит

#### Scenario: Degraded BM25-хиты с оценкой ниже 0.35 не отбрасываются в BM25Index, Assemble и HybridSearch
- **GIVEN** локальный `BM25Index` с небольшим корпусом, где релевантный документ получает Okapi BM25 score `0.20` (`Degraded: true`), а косинусный `ScoreThreshold` равен `0.35`
- **WHEN** выполняются `BM25Index.Search`, `contextpack.HybridSearch` и `contextpack.Assemble`
- **THEN** degraded BM25-хит с `Score = 0.20` сохраняется в результатах, тогда как недеградированный семантический хит (`Degraded: false`, `Score = 0.20`) по-прежнему отфильтровывается

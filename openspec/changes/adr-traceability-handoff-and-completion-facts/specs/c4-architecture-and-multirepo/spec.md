# Delta Spec: c4-architecture-and-multirepo

## ADDED Requirements

### Requirement: Стандартизованный парсинг и резолв `adrs.affects_c4` и `adrs.ticket_key` с обратной совместимостью

Резолвер `internal/api/adr_refs.go` MUST поддерживать канонический структурированный формат ссылок `adrs.affects_c4` и детерминированно преобразовывать их в безопасные относительные канонические URL CTX Hub:
- `repo:<repo_id>` -> канонический URL архитектуры репозитория (`/<project>/<repo>/architecture` или `/architecture?repo=...`);
- `c2:<repo_id>:<container_id>` -> URL C3-представления с фильтром по контейнеру (`/<project>/<repo>/architecture?view=c3&container=<container_id>#c3-components`);
- `c3:<repo_id>:<component_id>` -> URL C3-представления компонента (`/<project>/<repo>/architecture?view=c3#c3-components`, с `&container=<cid>` при объявленном `container_id`);
- `spec:<repo_id>:<slug>` -> канонический URL спецификации (`/<project>/<repo>/specs/<slug>` или `/specs/<slug>` при пустом `<repo_id>`).

Для обратной совместимости с существующими ADR резолвер MUST поддерживать голые идентификаторы без префикса, детерминированно сопоставляя их в контексте репозитория и проекта ADR с зарегистрированными репозиториями, C2-контейнерами, C3-компонентами и спецификациями, а при отсутствии однозначного совпадения возвращать `Resolved = false` без генерации фиктивной ссылки. Любые небезопасные значения (содержащие `://`, `javascript:`, `data:`, `..`, `\`, ведущий `//` или управляющие символы) MUST отклоняться fail-closed (`Resolved = false`, пустой URL). Резолв `adrs.ticket_key` MUST искать задачу без учета регистра в пределах проекта (`GetTaskByProjectTicket` с резервным поиском по `ListTasks`) и возвращать канонический URL задачи (`/<project>/tasks/<key>` или `/tasks/{id}`).

#### Scenario: Структурированные префиксы, голые ID и fail-closed защита от небезопасных ссылок `affects_c4`
- **GIVEN** репозиторий `acme/payments` (`project_id = "acme"`, `repo_slug = "payments"`) с C2-контейнером `payments-api`, C3-компонентом `api` (`container_id = "payments-api"`), спецификацией `payments-contract` и задачей `SDD-90`
- **WHEN** `ResolveADRC4Ref` вызывается для `repo:acme/payments`, `c2:acme/payments:payments-api`, `c3:acme/payments:api`, `spec:acme/payments:payments-contract`, голого `payments-api`, голого `payments-contract`, а также небезопасных строк `spec:acme/payments:../../etc` и `javascript:alert(1)`
- **THEN** структурированные и совместимые голые ссылки разрешаются в канонические относительные URL `/acme/payments/architecture...` и `/acme/payments/specs/payments-contract`
- **AND** небезопасные строки возвращают `Resolved = false` и пустой URL
- **AND** `ResolveADRTicketURL` для `SDD-90` (включая `sdd-90`) возвращает канонический URL задачи `/acme/tasks/SDD-90` (или `/tasks/{id}` при отсутствии проектной привязки).

### Requirement: Подбор релевантных ADR по `C4Ref` и `TicketKey` в `ContextPack`

Сборщик контекста `internal/contextpack/pack.go` (`contextpack.Request` и `contextpack.Assemble`) MUST поддерживать передачу `TicketKey`, `C4Ref` и `C4Refs` при подборе ADR из `store.ADRStore`, а также автоматически выводить `TicketKey` из разрешенной задачи (`TaskID`) и `C4Refs` из разрешенной спецификации (`spec:<repo>:<slug>` и голый `<slug>`) и репозитория (`repo:<repo>`). При отборе ADR система MUST:
- сохранять строгую изоляцию по `ProjectID` / `RepoName` и соблюдать лимит выборки (`Limit = 5`);
- приоритизировать точные совпадения по `TicketKey` и `C4Ref` (поддерживая как канонические префиксные, так и голые legacy-ссылки), дедуплицировать результаты по `ADR.ID` и дополнять свободные слоты результатами по `Query` и резервной выборкой репозитория.

#### Scenario: `contextpack.Assemble` подбирает релевантные ADR по `TicketKey` и `C4Ref` в рамках проекта
- **GIVEN** в проекте `acme` сохранены `ADR-1` (`ticket_key = "SDD-55"`), `ADR-2` (`affects_c4 = ["c3:acme/payments:api"]`), `ADR-3` (`affects_c4 = ["payments-contract"]`) и посторонний `ADR-other` в проекте `beta` с тем же `ticket_key = "SDD-55"`
- **WHEN** вызывается `contextpack.Assemble` для проекта `acme`, репозитория `acme/payments` с `TicketKey = "SDD-55"`, `C4Ref = "c3:acme/payments:api"` и `SpecSlug = "payments-contract"`
- **THEN** `Response.ADRs` содержит дедуплицированные `ADR-1`, `ADR-2` и `ADR-3` в детерминированном порядке
- **AND** `ADR-other` из проекта `beta` исключен из ответа.

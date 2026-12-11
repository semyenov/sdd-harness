# Design: Согласование слияния SDD-101 Wave 2 с main (C1-C4 и task_spec_links)

## 1. Архитектурные границы (C3 `openspec/architecture.yaml`)

Изменение затрагивает исключительно существующий компонент `api` (`internal/api`, `internal/api/views`). Изменения в `openspec/architecture.yaml` не требуются. Граница OpenViking AGPL-3.0 сохраняется без изменений: все SSR-страницы читают данные только через `store.Repository` внутри `ctx-serve`, без прямых записей агентов в `viking://resources/`.

## 2. План разрешения конфликтов по 5 файлам

### 2.1 `internal/api/architecture_page.go`
- Сохранить все C1-C4 улучшения из `main` (контейнеры, C3-компоненты, переходы в спецификации и ADR, интерактивный SVG).
- Сохранить выделение `handleGetArchitectureHTML(w, req, deps)` и использование `resolveActiveRepo(req)` / `resolvedRouteScopeFromCtx(ctx)` так, чтобы `/<project>/architecture` и `/<project>/<repo>/architecture` применяли явный scope из URL и не читали/не перезаписывали cookie `ctx_repo`.
- При отсутствии дублирующей регистрации маршрутов гарантировать, что `/architecture` и иерархические маршруты делят один обработчик без паники chi на дублирующихся паттернах.

### 2.2 `internal/api/specs_page.go`
- Объединить загрузку связанных C2-контейнеров, C3-компонентов, репозиториев-потребителей (`ListRepoDependents`), релевантных ADR (`RelevantADRs`) и `task_spec_links` из `main` внутри единого рендерера `renderSpecDetailHTML`.
- Сохранить полную поддержку неизменяемых ревизий из `GetSpecRevision` / `ListSpecRevisions` (снимок `revRec.BodyMarkdown`, `Status`, `ContentSHA256`, `ApprovedBy`, `CreatedAt`) для `/<project>/<repo>/specs/{slug}/revisions/{rev}` и `/specs/{slug}/revisions/{rev}`.
- Исключить конфликт регистраций маршрутов: убедиться, что `/{project}/{repo}/specs/{slug}`, `/{project}/{repo}/specs/{slug}/revisions/{rev}`, `/specs/{slug}` и `/specs/{slug}/revisions/{rev}` зарегистрированы ровно один раз через согласованные обработчики.
- Сохранить строгую изоляцию прямых ссылок от `ctx_repo` (`routeScopeDirectEntity` / `routeScopeExplicit`), аутентификацию строго до чтения БД, `302 Found` с сохранением query params, ACL/exposure-фильтрацию до редиректа и дизамбигуации (исключая отозванные и карантинные материалы) и единый `404 Not Found` без existence oracle.

### 2.3 `internal/api/views/spec_detail.templ` и `internal/api/views/spec_detail_templ.go`
- Объединить структуру `SpecDetailPageData`, сохранив поля обеих веток:
  - Из `main`: `SpecKind`, `RepoArchURL`, `RequestedRevision`, `LatestCanonicalPath`, `LinkedContainers`, `LinkedComponents`, `ConsumerRepos`, `RelevantADRs`, а также `SpecArchLink`, `SpecArchComponentLink`, `SpecConsumerRepo`, `SpecDisambiguationOption`, `SpecDisambiguationPageData` (если используются тестами/обработчиками `main`).
  - Из `sdd-101-unified-urls-wave2`: `SpecID`, `ProjectID`, `RepoSlug`, `RepoSpecsURL`, `LatestRevision`, `IsPinnedRevision`, `IsHistoricalRevision`, `LatestSpecURL`, `PinnedRevisionURL`, `Revisions []SpecRevisionLink`.
- В разметке `SpecDetailPage` одновременно рендерить:
  - Видимую полосу контекста с `data-spec-repo-badge="true"`, `data-spec-revision-badge="true"`, `data-spec-id-badge="true"`;
  - Баннер закрепленной ревизии `data-spec-revision-banner="true"` со ссылкой `data-spec-latest-link="true"` на актуальную версию и отключением head-действий на исторической ревизии;
  - Блоки C2-контейнеров, C3-компонентов, потребителей контракта (`ConsumerRepos`) и релевантных ADR (`RelevantADRs`) в паспорте и контенте;
  - Список ревизий в паспорте со ссылками на `/revisions/{rev}`.
- Перегенерировать `internal/api/views/spec_detail_templ.go` командой `templ generate -path internal/api/views` (никаких ручных правок в `*_templ.go`).

### 2.4 `internal/api/canonical_urls_test.go`
- Сохранить все 10 тестовых функций из `main` (`TestLegacyShortRoutesReturn404`, `TestCanonicalSpecURLDisambiguatesDuplicateSlugsAcrossRepos`, `TestCanonicalSpecURLIgnoresCookieAndPreservesPreferences`, `TestCanonicalSpecRevisionRoute`, `TestLegacySpecUUIDAndUnambiguousSlugRedirect`, `TestLegacyAmbiguousSpecSlugShowsAccessiblePickerOnly`, `TestSpecNotFoundAndInaccessibleDoNotLeakMetadata`, `TestCanonicalProjectTaskURLAndLegacyRedirect`, `TestReservedRootSegmentsNotShadowedByCanonicalRoutes`, `TestSpecDetailShowsOwnerC2C3AndConsumers`).
- Привести `TestLegacyShortRoutesReturn404` к единому контракту (авторизованный запрос и структурные неизвестные пути возвращают `404`, без противоречия с auth-first защитой от existence oracle).

## 3. Безопасность, ошибки и отказоустойчивость

- **Нулевой existence oracle:** аутентификация (`authenticateHTTPRequest`) выполняется до любых запросов в `store.Repository`; отсутствующие, запрещенные ACL (`canAccessTaskMail`) и отозванные/карантинные ресурсы возвращают единый `404 Not Found` без `Location`-утечек и без упоминания в экране дизамбигуации.
- **CSP и HTML-инварианты:** все шаблоны соблюдают строгий `Content-Security-Policy`, `Cache-Control: no-store`, нулевое количество inline `style=""` и внешних URL.
- **Ошибки хранилища:** `store.ErrNotFound` преобразуется в `404 Not Found`, прочие ошибки БД -- в `500 Internal Server Error` без раскрытия внутренних деталей.

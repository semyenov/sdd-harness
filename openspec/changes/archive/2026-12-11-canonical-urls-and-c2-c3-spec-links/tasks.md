# Tasks: Единые канонические URL и связность C2 -> C3 -> Specs

## 1. Манифест C4 и ContextPack L1
- [ ] 1.1 Заполнить `container_id` (для одноконтейнерных C3-компонентов; общие библиотеки оставить без `container_id` с явным YAML-комментарием) и `specs[]` в `openspec/architecture.yaml`; проверить `ctx agent arch check --dir .` (ожидает операторского применения из-за `oversight_protected_path`; точный патч подготовлен и передан координатору).
- [x] 1.2 Пробросить `container_id` и `specs[]` в `archComponentL1DTO` и `buildC4L1ArchitectureOverview` в `internal/contextpack/pack_arch_l1.go`; добавить герметичные unit-тесты в `internal/contextpack/`.

## 2. Классификация контрактов в `POST /api/v1/repos/register`
- [x] 2.1 В `internal/api/repos_api.go` извлекать `exposes[]` из корня `architecture_json` и `containers[].exposes[]` и передавать `spec_kind="contract"` в `UpsertSpecForRepo` для объявленных контрактов (и `"internal"` для остальных).
- [x] 2.2 Добавить тесты в `internal/api/repos_api_test.go`, проверяющие установку `spec_kind="contract"` для `exposes[]` (корень и контейнер) и `spec_kind="internal"` для внутренних спецификаций.

## 3. Канонические URL, защита от коллизий и legacy-редиректы
- [x] 3.1 Создать `internal/api/canonical_urls.go`: таблица зарезервированных корневых сегментов (`reservedRootSegments`), `CheckCanonicalRouteCollisions`, генераторы канонических URL (`CanonicalSpecURL`, `CanonicalSpecRevisionURL`, `CanonicalProjectArchitectureURL`, `CanonicalRepoArchitectureURL`, `CanonicalProjectTaskURL`), обратный резолвер `(project, repo) -> repo_id`, регистрация маршрутов `registerCanonicalURLRoutes` (`/{project}/tasks/{key}`, `/{project}/architecture`, `/{project}/{repo}/architecture`, `/{project}/{repo}/specs/{slug}`, `/{project}/{repo}/specs/{slug}/revisions/{rev}` и обертка legacy-редиректа `/tasks/{task_id}`).
- [x] 3.2 Подключить `registerCanonicalURLRoutes(r, deps)` в `internal/api/server.go` строго после регистрации всех глобальных и системных маршрутов.
- [x] 3.3 В `internal/api/specs_page.go` перевести генерацию ссылок на канонические URL, реализовать cookie-независимое разрешение `/<project>/<repo>/specs/<slug>` и `/revisions/{rev}`, редиректы со старых `/specs/{slug}`/`/specs/{uuid}`/`/specs/{slug}?repo=...`, SSR-страницу выбора при неоднозначном `slug` (только среди доступных документов) и anti-oracle `404` для неизвестных/недоступных документов.

## 4. Связность C2 -> C3 -> Specs на `/architecture` и странице спецификации
- [x] 4.1 Обновить `internal/api/architecture_svg.go`: добавить `ContainerID` и `Specs` в `archComponentDTO`, `Exposes` в `archManifestDTO`; сделать клик по C2-контейнеру фильтрующим C3 (`?view=c3&container=<id>#c3-components`), фильтровать C3 SVG при заданном `container` и перевести все ссылки контрактов в C2/Landscape SVG на канонические URL без потери `repo`.
- [x] 4.2 Обновить `internal/api/architecture_page.go`, `internal/api/views/architecture.templ` и регенерировать `internal/api/views/architecture_templ.go`: поддержка канонических URL проекта/репозитория (без чтения/изменения `ctx_repo`), фильтрация C3 по `?container=`, вычисление `UsedByContainers` для компонентов без `container_id` с явной пометкой «принадлежность не объявлена», вывод ссылок на `specs[]` и контракты по каноническим URL.
- [x] 4.3 Обновить `internal/api/specs_page.go`, `internal/api/views/spec_detail.templ` и регенерировать `internal/api/views/spec_detail_templ.go`: отображение репозитория-владельца, `SpecID`, канонической ссылки для копирования, ревизии `/revisions/{rev}`, привязанных C2-контейнеров и C3-компонентов, потребляющих репозиториев (`repo_dependencies`) и шаблона disambiguation-страницы.

## 5. Тесты и полная верификация
- [x] 5.1 Расширить `internal/api/canonical_urls_test.go` герметичными тестами на все сценарии `d09807e9` и `2fa3768c` (коллизии с системными путями, 2 репо с одинаковым `slug`, независимость от `ctx_repo` и сохранение cookie, чистый браузер после входа, UUID-редирект, disambiguation только среди доступных, anti-oracle 404, ревизии `/revisions/{rev}`, единый проектный адрес мульти-репозиторной задачи и legacy-редирект `/tasks/{id}`).
- [x] 5.2 Обновить и дополнить `internal/api/architecture_page_test.go`, `internal/api/architecture_svg_test.go`, `internal/api/c4_interactive_svg_test.go` (фильтрация C3 по клику C2, «принадлежность не объявлена» + список использующих контейнеров, канонические ссылки на спеки/контракты, отображение C2/C3 и потребителей на странице спецификации).
- [x] 5.3 Выполнить полную верификацию: `go vet`, `golangci-lint`, `go test -race`, `ctx agent arch check --dir .`, `ctx agent spec validate --dir . --change canonical-urls-and-c2-c3-spec-links`.

## Scenario -> Test Mapping

| OpenSpec Scenario | Test Function / Verification |
|---|---|
| Открытие канонической ссылки на спецификацию при другом выбранном `ctx_repo` и в чистой сессии | `TestCanonicalSpecURLIgnoresCookieAndPreservesPreferences` (`internal/api/canonical_urls_test.go`) |
| Одноименные спецификации в двух репозиториях получают разные канонические адреса | `TestCanonicalSpecURLDisambiguatesDuplicateSlugsAcrossRepos` (`internal/api/canonical_urls_test.go`) |
| Открытие закрепленной ревизии спецификации `/<project>/<repo>/specs/<slug>/revisions/<rev>` и fail-closed 404/400 | `TestCanonicalSpecRevisionRoute` (`internal/api/canonical_urls_test.go`) |
| Редирект старой UUID-ссылки `/specs/{uuid}` и однозначной `/specs/{slug}` на канонический адрес | `TestLegacySpecUUIDAndUnambiguousSlugRedirect` (`internal/api/canonical_urls_test.go`) |
| Неоднозначный старый адрес `/specs/{slug}` предлагает выбор только среди доступных документов | `TestLegacyAmbiguousSpecSlugShowsAccessiblePickerOnly` (`internal/api/canonical_urls_test.go`) |
| Неизвестный ID или недоступная спецификация не раскрывает название и репозиторий | `TestSpecNotFoundAndInaccessibleDoNotLeakMetadata` (`internal/api/canonical_urls_test.go`) |
| Мульти-репозиторная задача одного проекта открывается по единому проектному адресу и редиректит с `/tasks/{id}` | `TestCanonicalProjectTaskURLAndLegacyRedirect` (`internal/api/canonical_urls_test.go`) |
| Зарезервированные корневые пути не перехватываются проектной маршрутизацией | `TestReservedRootSegmentsNotShadowedByCanonicalRoutes` (`internal/api/canonical_urls_test.go`) |
| Страница спецификации отображает владельца, каноническую ссылку, C2/C3 компоненты и потребляющие репозитории | `TestSpecDetailShowsOwnerC2C3AndConsumers` (`internal/api/canonical_urls_test.go`) |
| `POST /api/v1/repos/register` проставляет `spec_kind="contract"` для `exposes[]` | `TestRepoRegisterMarksExposedSpecsAsContract` (`internal/api/repos_api_test.go`) |
| `openspec/architecture.yaml` заполняет `container_id` и `specs[]` и проходит `arch check` | `ctx agent arch check --dir .` |
| Клик по C2-контейнеру на `/architecture` фильтрует C3-компоненты и сохраняет канонические ссылки на контракты | `TestArchitectureC2ClickFiltersC3AndUsesCanonicalLinks` (`internal/api/architecture_page_test.go`, `internal/api/c4_interactive_svg_test.go`) |
| Компоненты без `container_id` показывают «принадлежность не объявлена» и список использующих контейнеров | `TestArchitectureUnassignedC3ShowsConsumingContainers` (`internal/api/architecture_page_test.go`) |
| `buildC4L1ArchitectureOverview` включает `container_id` и `specs[]` в `ArchitectureOverview` | `TestContextPackArchL1IncludesContainerAndSpecs` (`internal/contextpack/pack_arch_l1_test.go`) |

# Proposal: Согласование слияния SDD-101 Wave 2 с main (C1-C4 и task_spec_links)

## Why

Архивированная ветка `sdd-101-unified-urls-wave2` (`cb52e8278bab`) реализует иерархическую маршрутизацию `/projects`, `/<project>/...`, `/<project>/<repo>/...`, просмотр неизменяемых ревизий `/revisions/{rev}`, изоляцию прямых ссылок от cookie `ctx_repo` (`SDD-97`), редиректы `302 Found` и чистый `templ` экран дизамбигуации без existence oracle.

За время параллельной работы в `main` (`f485c786` и последующие коммиты до `32a61abb`) были слиты изменения C1-C4 навигации (`canonical-urls-and-c2-c3-spec-links`), граф трассируемости `task_spec_links` / ADR (`task-spec-revision-and-evidence-graph`, `wave2-merge-reconcile`) и тесты канонических URL, что вызвало конфликты слияния в 5 файлах:
- `internal/api/architecture_page.go`
- `internal/api/specs_page.go`
- `internal/api/views/spec_detail.templ`
- `internal/api/views/spec_detail_templ.go`
- `internal/api/canonical_urls_test.go`

Цель данного изменения -- зафиксировать единый контракт согласования обоих наборов возможностей без потери инвариантов ни одной из сторон и подготовить чистое слияние ветки с `main`.

## What Changes

1. **Согласование `internal/api/architecture_page.go`:** сохранить C1-C4 интерактивную навигацию, ссылки C2/C3 -> спецификации и маршруты из `main`, одновременно сохранив извлеченный обработчик `handleGetArchitectureHTML` с поддержкой `resolvedRouteScope` для `/<project>/architecture` и `/<project>/<repo>/architecture` без зависимости от `ctx_repo`.
2. **Согласование `internal/api/specs_page.go` и `internal/api/views/spec_detail.templ` (+ перегенерация `spec_detail_templ.go`):** объединить отображение контекста C2-контейнеров, C3-компонентов, репозиториев-потребителей, релевантных ADR и `task_spec_links` из `main` с атрибутами контекста ревизии Волны 2 (`data-spec-repo-badge`, `data-spec-revision-badge`, `data-spec-revision-banner`, `data-spec-latest-link`, история ревизий в паспорте, отключение head-мутаций на исторических ревизиях) и единым `templ` рендерингом дизамбигуации без утечки недоступных/отозванных спецификаций.
3. **Согласование `internal/api/canonical_urls_test.go`:** сохранить все тесты канонических URL, C2/C3/consumers и защиты от утечки метаданных из `main`, а также обновленный `TestLegacyShortRoutesReturn404` и совместимость с `TestSDD101Wave2_*` без дублирования маршрутов в chi-роутере.
4. **Синхронизация с `main` (`ctx agent merge-sync --dir .`) и полная верификация:** перегенерировать `internal/api/views/spec_detail_templ.go`, проверить отсутствие дубликатов маршрутов и прогнать `go test -race`, `go vet`, `ctx agent arch check` и `ctx agent spec validate`.

## Boundaries & Constraints

- **Стек Go 1.26+ (единый `go.mod`):** только чистый Go и `a-h/templ`; без Node.js, Bun, TypeScript или Python.
- **Два бинарника (`cmd/ctx`, `cmd/ctx-serve`) и PostgreSQL 17:** без новых миграций БД и без изменений `openspec/architecture.yaml`.
- **Граница OpenViking AGPL-3.0:** без изменений; все записи в `viking://resources/` проходят только через governance-слой `control-plane`.
- **Безопасность и конфиденциальность:** строгий CSP, `Cache-Control: no-store`, отсутствие inline `style=""`, аутентификация строго до чтения БД, единый `404 Not Found` без existence oracle, отсутствие PII/секретов в логах и спецификациях.

## Non-Goals

- Выполнение переключения всех ссылок Web UI/CLI/MCP/уведомлений (Волна 3 `SDD-101`).
- Изменение схемы БД или `sqlc` запросов (уже реализованы в Волне 1 и `main`).
- Откат или ослабление любых C1-C4, `task_spec_links`, ADR или SDD-101/SDD-97 проверок.

# Design: git-spec-lifecycle-reconciliation

## Architecture

Сверка жизненного цикла Git-спецификаций (reconciliation) выполняется в конце каждого успешного прохода `gitsource.Sync` в пакете `internal/sources/git` и опирается на инварианты владения в `internal/store` и отображение/согласование в `internal/api`.

1. **Полный снимок коммита (Commit Snapshot Truth):**
   - `gitsource.Sync` уже получает полный список путей целевого коммита через `git ls-tree -r --name-only <commitSHA>` (`rawRels`).
   - Из `rawRels` формируется множество `presentPaths` (все файлы, реально присутствующие в дереве коммита до применения `allowlist`, `.ctxignore` и сканера секретов) и множество `activeSpecSlugs` (все `capability`-слаги, представленные в коммите каноническими `openspec/specs/<slug>/spec.md` или активными дельтами при отсутствии базовой спецификации).
2. **Сверка материалов и спецификаций в рамках источника (`source_id` / `repo_name`):**
   - После обработки всех присутствующих файлов индексатор запрашивает ранее синхронизированные активные материалы данного `sourceID`.
   - Если `path` материала отсутствует в `presentPaths`, материал помечается отозванным (без физического удаления истории ревизий в PostgreSQL).
   - Если отозванный материал соответствовал спецификации `(specRepoName, slug)` и `slug` отсутствует в `activeSpecSlugs`, спецификация переводится в статус `superseded`, а открытые Action Pages `spec_approve` для `(specRepoName, slug)` закрываются с указанием причины (не затрагивая другие репозитории с тем же `slug`).
   - Если файл присутствует в `presentPaths`, но был отфильтрован `allowlist`, `.ctxignore` или заблокирован fail-closed сканером секретов, он **не** попадает в список на отзыв.
3. **Восстановление при возвращении файла (Re-appearance):**
   - Если ранее отозванный файл возвращается в дерево коммита, он проходит стандартный пайплайн `gitsource.Sync` (allowlist, `.ctxignore`, fail-closed сканер секретов, маскирование PII).
   - `CommitSourceVersion` восстанавливает материал и, если связанная спецификация находится в статусе `superseded`, открывает новую ревизию в статусе `draft` даже при совпадении `current_sha256` с последней ревизией до отзыва.
4. **Запрет согласования устаревших ревизий и видимость в UI:**
   - Обработчики `spec_approve` (`internal/api/decision_actions.go`, `action_pages_respond.go`) отклоняют одобрение, если целевая ревизия отозвана или спецификация имеет статус `superseded`.
   - `GET /specs` по умолчанию и Cmd+K (`internal/api/ui_search.go`) исключают записи со статусом `superseded`; `GET /specs?status=superseded` отображает их статус и метаданные.

## Code Map

- `internal/sources/git/sync.go` -- построение `presentPaths`/`activeSpecSlugs` из `git ls-tree`, вызов сверки удалённых материалов/спецификаций после цикла обработки, учёт `repo_name` при закрытии Action Pages, расширение `SyncSummary` счётчиками отозванных/устаревших записей.
- `internal/sources/git/sync_test.go` -- автоматизированные тесты на удаление файла, консолидацию, защиту от ложного отзыва (`allowlist`/`.ctxignore`/secret), возвращение файла с тем же SHA-256 и изоляцию по `source_id`/`repo_name`.
- `internal/store/interface.go`, `internal/store/postgres.go`, `internal/store/memory.go`, `internal/store/queries/specs.sql`, `internal/store/dbgen/specs.sql.go` -- методы получения активных материалов источника, отзыва материала, перевода спецификации в `superseded` и создания новой ревизии `draft` при восстановлении (включая совпадение SHA-256).
- `internal/api/decision_actions.go`, `internal/api/action_pages_respond.go`, `internal/api/action_pages_ssr.go` -- блокировка одобрения отозванной/`superseded` ревизии и фильтрация Action Pages по области владения.
- `internal/api/specs_page.go`, `internal/api/ui_search.go` -- фильтрация `superseded` из списка `/specs` по умолчанию и Cmd+K, поддержка вкладки `/specs?status=superseded`.

## Spec Change Log

<!-- Append-only: record triggering finding, amended section, known-bad state avoided, and KEEP instructions. -->
- 2026-12-10: Первичная актуализация спецификации относительно текущего `internal/sources/git/sync.go` на базе `main` (`aa1d353`).

## Review Triage Log

<!-- Append-only: record per-pass triage counts (intent_gap, bad_spec, patch, defer, reject) and addressed findings. -->

## Verification Strategy

- Unit- и интеграционные тесты в `internal/sources/git/sync_test.go`, `internal/store/core_integrity*_test.go`, `internal/api/core_integrity_test.go`, `internal/api/ui_search_test.go`, `internal/api/editorial_ui_test.go`.
- Полный прогон `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) и `ctx agent arch check --dir .`.
- Проверка миграций/запросов PostgreSQL 17 на одноразовой БД (`SDD_TEST_POSTGRES_DSN=... make test-postgres`) при изменении `internal/store/`.

# Delta Spec: sources-and-personal-connectors

## ADDED Requirements

### Requirement: Сверка жизненного цикла Git-материалов и спецификаций по полному снимку коммита
При каждом успешном запуске `gitsource.Sync` пакет `internal/sources/git` SHALL сверять ранее синхронизированные активные материалы данного `source_id` с полным списком файлов целевого коммита (`git ls-tree -r --name-only <commit_sha>`), полученным до применения `allowlist`, `.ctxignore` и сканера секретов. Если файл материала фактически отсутствует в полном снимке коммита, индексатор MUST отозвать этот материал без физического удаления истории ревизий в PostgreSQL. Если отозванный материал соответствовал спецификации `(repo_name, slug)` и данный `slug` больше не представлен ни одним активным файлом в снимке этого источника, спецификация MUST быть переведена в статус `superseded`, а открытые Action Pages `spec_approve` для `(repo_name, slug)` MUST быть закрыты без затрагивания других репозиториев с тем же `slug`. Индексатор MUST NOT использовать отсутствие файла в отфильтрованной выборке (`allowlist`, `.ctxignore` или блокировка fail-closed сканером секретов) как основание для отзыва материала или перевода спецификации в `superseded`.

#### Scenario: Отзыв материала и перевод спецификации в superseded при удалении файла из Git
- **GIVEN** Git-источник ранее синхронизировал `openspec/specs/legacy-cap/spec.md` для репозитория `repo-a`, а в другом репозитории `repo-b` существует открытая Action Page `spec_approve` для одноименного `slug="legacy-cap"`
- **WHEN** в новом коммите `repo-a` файл `openspec/specs/legacy-cap/spec.md` удалён и выполняется `gitsource.Sync`
- **THEN** материал `repo-a` отзывается с сохранением истории ревизий, спецификация `(repo-a, legacy-cap)` переходит в статус `superseded`, а открытая `spec_approve` Action Page для `repo-a` закрывается
- **AND** спецификация и открытая Action Page для `(repo-b, legacy-cap)` остаются нетронутыми

#### Scenario: Отсутствие ложного отзыва при исключении через allowlist, .ctxignore или сканер секретов
- **GIVEN** ранее синхронизированные файлы `docs/guide.md`, `openspec/specs/ignored-cap/spec.md` и `openspec/specs/secret-cap/spec.md` всё ещё присутствуют в дереве целевого коммита Git
- **WHEN** `docs/guide.md` исключается из `allowlist`, `openspec/specs/ignored-cap/spec.md` попадает под правило `.ctxignore`, а в `openspec/specs/secret-cap/spec.md` появляется секретный токен, и выполняется `gitsource.Sync`
- **THEN** ни один из этих трёх материалов не отзывается и связанные спецификации не переводятся в статус `superseded`
- **AND** для файла с секретом фиксируется fail-closed отказ `source.ingest` с `decision="deny"` в `audit_events`

### Requirement: Восстановление возвращённых Git-спецификаций и видимость статуса superseded
При возвращении ранее удалённого файла спецификации в дерево целевого коммита `gitsource.Sync` SHALL обработать файл обычным путём загрузки (проверка `allowlist`, `.ctxignore`, fail-closed сканирование секретов, маскирование PII), восстановить материал и открыть для `superseded` спецификации новую ревизию в статусе `draft` — в том числе если SHA-256 содержимого совпадает с прежней ревизией до отзыва. Согласование (`spec_approve`) отозванной или `superseded` ревизии MUST отклоняться с ошибкой. Страница `/specs` по умолчанию и глобальный поиск Cmd+K MUST скрывать спецификации со статусом `superseded`, тогда как вкладка `/specs?status=superseded` SHALL отображать их статус и метаданные.

#### Scenario: Восстановление удалённой спецификации с тем же SHA-256 открывает новую ревизию draft
- **GIVEN** спецификация `(repo-a, restored-cap)` была переведена в статус `superseded` после удаления `openspec/specs/restored-cap/spec.md`
- **WHEN** в следующем коммите файл `openspec/specs/restored-cap/spec.md` возвращается с тем же содержимым (идентичным SHA-256) и выполняется `gitsource.Sync`
- **THEN** файл проходит fail-closed сканирование секретов и маскирование PII, материал восстанавливается, а для `(repo-a, restored-cap)` создаётся новая ревизия с увеличенным номером в статусе `draft`

#### Scenario: Запрет одобрения superseded ревизии и фильтрация в /specs и Cmd+K
- **GIVEN** спецификация `(repo-a, legacy-cap)` находится в статусе `superseded`
- **WHEN** пользователь пытается одобрить её через `spec_approve`, открывает `/specs`, выполняет поиск через Cmd+K и открывает `/specs?status=superseded`
- **THEN** попытка одобрения `superseded` ревизии отклоняется, запись отсутствует в `/specs` по умолчанию и в результатах Cmd+K
- **AND** на вкладке `/specs?status=superseded` отображаются статус `superseded` и метаданные спецификации

## Scenario -> Test Mapping

| Scenario | Test |
| --- | --- |
| Отзыв материала и перевод спецификации в superseded при удалении файла из Git | `internal/sources/git/sync_test.go::TestSyncReconcilesDeletedSpecScopedByRepo` |
| Отсутствие ложного отзыва при исключении через allowlist, .ctxignore или сканер секретов | `internal/sources/git/sync_test.go::TestSyncDoesNotRevokeFilteredOrSecretBlockedFiles` |
| Восстановление удалённой спецификации с тем же SHA-256 открывает новую ревизию draft | `internal/sources/git/sync_test.go::TestSyncRestoresSupersededSpecWithSameSHAAsNewDraft` |
| Запрет одобрения superseded ревизии и фильтрация в /specs и Cmd+K | `internal/api/core_integrity_test.go::TestSpecApproveRejectsSupersededAndVisibilityFilters` |

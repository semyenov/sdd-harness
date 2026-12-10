---
owned_paths:
  - internal/sources/git
  - internal/store/postgres.go
  - internal/store/memory.go
  - internal/store/interface.go
  - internal/store/postgres_reliability.go
  - internal/store/memory_reliability.go
  - internal/store/multirepo_*.go
  - internal/store/queries/specs.sql
  - internal/store/dbgen/specs.sql.go
  - internal/store/core_integrity*_test.go
  - internal/api/decision_actions.go
  - internal/api/action_pages_respond.go
  - internal/api/action_pages_ssr.go
  - internal/api/specs_page.go
  - internal/api/ui_search.go
  - internal/api/ui_search_test.go
  - internal/api/core_integrity_test.go
  - internal/api/editorial_ui_test.go
---
# Сверка жизненного цикла Git-спецификаций

## Why

После удаления или консолидации спецификаций Git-синхронизация в `main` (`internal/sources/git/sync.go`) продолжает показывать ранее загруженные материалы и спецификации как актуальные. Прототип в отдельной ветке (`6913d65`) закрывал страницы согласования по одному `slug` без учёта области владения репозитория и определял отсутствующие материалы по результатам фильтрации, что приводило к ложным отзывам при срабатывании `allowlist`, `.ctxignore` или сканера секретов. Необходимо перенести сверку жизненного цикла с проверкой области владения (`source_id` / `repo_name`) и фактического отсутствия файла в полном снимке целевого коммита Git.

## What Changes

- По полному снимку целевого коммита (`git ls-tree -r --name-only <commit_sha>`) сверяем материалы одного зарегистрированного Git-источника (`source_id`). Фактическое удаление файла из дерева коммита отзывает материал и переводит связанную спецификацию в статус `superseded`, если данный `capability` больше не представлен ни одним активным файлом в снимке этого источника.
- Файлы, присутствующие в полном снимке коммита, но исключённые через `allowlist`, `.ctxignore` или заблокированные fail-closed сканером секретов, не считаются удалёнными и не вызывают отзыв материала или перевод спецификации в `superseded`.
- При возвращении ранее удалённого файла в Git содержимое проходит обычный путь загрузки (проверка `allowlist`, `.ctxignore`, fail-closed сканирование секретов, маскирование PII), материал восстанавливается, а для спецификации в статусе `superseded` открывается новая ревизия `draft` — в том числе при совпадении SHA-256 с прежней ревизией.
- Закрытие открытых `spec_approve` Action Pages выполняется строго в пределах области владения (`repo_name` + `slug`), а одобрение отозванной или `superseded` ревизии запрещено.
- Отдельная вкладка `/specs?status=superseded` сохраняет видимость статуса и метаданных устаревших спецификаций, тогда как из списка `/specs` по умолчанию и глобального поиска Cmd+K записи `superseded` исключаются.

## Boundaries & Constraints

- **Always:** Сверять область зарегистрированного источника (`source_id`) и репозитория (`repo_name`). Сохранять историю ревизий в PostgreSQL, fail-closed сканирование секретов, маскирование PII и публикацию через существующие операции governance.
- **Ask First:** Если понадобятся миграция данных между репозиториями или изменение публичного контракта REST API.
- **Never:** Использовать отсутствие файла в отфильтрованной выборке (`allowlist`, `.ctxignore`, результаты сканирования секретов) как доказательство удаления из Git. Закрывать Action Pages чужого репозитория по совпадению одного `slug`. Одобрять отозванную или `superseded` ревизию.

## Non-Goals

- Массовое исправление данных вручную, физическое удаление PostgreSQL-истории, изменение семантики `allowlist`/`.ctxignore` и переработка пространства имён OpenViking.
- Риск: Medium. Изменение влияет на Git sync, видимость и согласование спецификаций. Ошибочно удалённый в Git файл можно вернуть коммитом: следующая синхронизация восстановит материал и откроет новую ревизию `draft` (согласование потребуется заново).

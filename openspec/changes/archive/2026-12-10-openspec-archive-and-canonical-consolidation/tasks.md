# Tasks: openspec-archive-and-canonical-consolidation

## 1. Аудит и верификация вмерженных изменений

- [x] Зафиксировать исходные метрики `ctx agent spec audit` (`canonical`, `non_canonical`, `requirements`, `scenarios`).
- [x] Проверить по `git log main` статус реализации каждого из 22 активных изменений в `openspec/changes/`.

## 2. Архивация вмерженных изменений

- [x] Слить дельты подтвержденных вмерженных изменений в канонические спецификации `openspec/specs/<canonical>/spec.md`.
- [x] Перенести архивированные каталоги в `openspec/changes/archive/YYYY-MM-DD-<change>/`.
- [x] Удалить неиспользуемые grandfathered-записи из `openspec/config.yaml` (если все ссылавшиеся на них изменения архивированы).
- [x] Верификация: `ctx agent spec validate`.

## 3. Консолидация первой пачки неканонических capabilities (16 -> 3 канонические)

- [x] Консолидировать `spec-drift`, `diff-check`, `acceptance-gate`, `blind-review`, `review-verification` в `openspec/specs/openspec-governance/spec.md` и удалить исходные каталоги.
- [x] Консолидировать `architecture-check`, `c3-write-scope`, `c4-export-and-drift-gate`, `c4-multilang-c3-boundaries`, `c4-sdd-openspec-writescope-and-pack`, `multirepo-scoping-isolation` в `openspec/specs/c4-architecture-and-multirepo/spec.md` и удалить исходные каталоги.
- [x] Консолидировать `templ-migration`, `ui-v2-rewrite`, `ui-notification-center`, `polish-topnav-and-cmdk`, `global-repo-switcher-web-ui` в `openspec/specs/web-ui-and-design-system/spec.md` и удалить исходные каталоги.
- [x] Верификация: `ctx agent spec validate` и `ctx agent spec audit` (проверка снижения `non_canonical` с 56 до 40 без потери требований и сценариев).

## 4. Финальная проверка

- [x] Прогнать `ctx agent spec validate`.
- [x] Прогнать `ctx agent arch check --dir .`.
- [x] Прогнать `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) и убедиться, что тесты герметичны (`CTX_HOME`/`HOME`/`t.TempDir()`) и не затрагивают хостовый `~/.ctx` или `.worktrees/`.

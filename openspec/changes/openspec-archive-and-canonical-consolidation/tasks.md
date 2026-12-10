# Tasks: openspec-archive-and-canonical-consolidation

## 1. Аудит и верификация вмерженных изменений

- [ ] Зафиксировать исходные метрики `ctx agent spec audit` (`canonical`, `non_canonical`, `requirements`, `scenarios`).
- [ ] Проверить по `git log main` статус реализации каждого из 22 активных изменений в `openspec/changes/`.

## 2. Архивация вмерженных изменений

- [ ] Слить дельты подтвержденных вмерженных изменений в канонические спецификации `openspec/specs/<canonical>/spec.md`.
- [ ] Перенести архивированные каталоги в `openspec/changes/archive/YYYY-MM-DD-<change>/`.
- [ ] Удалить неиспользуемые grandfathered-записи из `openspec/config.yaml` (если все ссылавшиеся на них изменения архивированы).
- [ ] Верификация: `ctx agent spec validate`.

## 3. Консолидация первой пачки неканонических capabilities (16 -> 3 канонические)

- [ ] Консолидировать `spec-drift`, `diff-check`, `acceptance-gate`, `blind-review`, `review-verification` в `openspec/specs/openspec-governance/spec.md` и удалить исходные каталоги.
- [ ] Консолидировать `architecture-check`, `c3-write-scope`, `c4-export-and-drift-gate`, `c4-multilang-c3-boundaries`, `c4-sdd-openspec-writescope-and-pack`, `multirepo-scoping-isolation` в `openspec/specs/c4-architecture-and-multirepo/spec.md` и удалить исходные каталоги.
- [ ] Консолидировать `templ-migration`, `ui-v2-rewrite`, `ui-notification-center`, `polish-topnav-and-cmdk`, `global-repo-switcher-web-ui` в `openspec/specs/web-ui-and-design-system/spec.md` и удалить исходные каталоги.
- [ ] Верификация: `ctx agent spec validate` и `ctx agent spec audit` (проверка снижения `non_canonical` с 56 до 40 без потери требований и сценариев).

## 4. Финальная проверка

- [ ] Прогнать `ctx agent spec validate`.
- [ ] Прогнать `ctx agent arch check --dir .`.
- [ ] Прогнать `make check` (`go vet ./...`, `go test -race ./...`, `ctx agent spec validate`) и убедиться, что тесты герметичны (`CTX_HOME`/`HOME`/`t.TempDir()`) и не затрагивают хостовый `~/.ctx` или `.worktrees/`.

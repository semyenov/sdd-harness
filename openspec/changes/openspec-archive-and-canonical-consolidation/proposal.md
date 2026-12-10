# Proposal: openspec-archive-and-canonical-consolidation

## Why

По результатам `ctx agent spec audit` в репозитории накопилось два источника технического долга в `openspec/`:

1. **22 завершенных и вмерженных изменения** остаются в `openspec/changes/` вместо `openspec/changes/archive/YYYY-MM-DD-<change>/`, из-за чего активный каталог изменений зашумлен, а в `openspec/config.yaml` до сих пор удерживаются 6 grandfathered-исключений (`adr-management`, `auto-repo-id-cli-mcp`, `harness-auto-lease`, `layered-context-graph`, `multirepo-entity-scoping`, `ui-sse-repo-isolation`).
2. **56 неканонических capabilities** (из 67 всего) в `openspec/specs/` размывают каноническую таксономию 11 доменных возможностей (`openspec/config.yaml`).

Необходимо безопасно и детерминированно:
- архивировать уже вмерженные в `main` изменения из `openspec/changes/` в `openspec/changes/archive/`, слив их дельты в канонические спецификации;
- консолидировать первую пачку неканонических capabilities из `openspec/specs/` в 11 канонических capabilities без потери ни одного `### Requirement:` или `#### Scenario:`.

## What Changes

- **Архивация вмерженных изменений**: перенос подтвержденных по `git log main` изменений из `openspec/changes/<change>/` в `openspec/changes/archive/YYYY-MM-DD-<change>/` со слиянием дельт в `openspec/specs/<capability>/spec.md` и очисткой grandfathered-записей в `openspec/config.yaml` после архивации соответствующих изменений.
- **Консолидация первой пачки неканонических capabilities**: перенос требований и сценариев из первой пачки неканонических директорий `openspec/specs/<non-canonical>/spec.md` (по выводу `ctx agent spec audit`) в целевые канонические файлы `openspec/specs/<canonical>/spec.md` с последующим удалением опустевших неканонических директорий.
- **Спецификация правил архивации и консолидации**: добавление формальных требований и сценариев в `openspec/specs/openspec-governance/spec.md` (инвариант сохранности требований/сценариев, верификация через `ctx agent spec audit` и `ctx agent spec validate`).

## Boundaries & Constraints

- **Owned paths**: исключительно `openspec/`.
- **Запрещено изменять**: `cmd/`, `internal/`, `go.mod`, миграции БД и production-код.
- **Инвариант сохранности**: суммарное количество уникальных требований и сценариев при консолидации не должно уменьшаться (за исключением явной дедупликации идентичных блоков, зафиксированной в отчете); каждый `### Requirement:` и `#### Scenario:` сохраняет валидный формат RFC 2119 и `GIVEN`/`WHEN`/`THEN`.
- **Верификация**: после каждой пачки изменений обязательно прохождение `ctx agent spec validate` и уменьшение счетчика `non_canonical` в `ctx agent spec audit`.

## Non-Goals

- Изменение Go-кода валидатора (`internal/openspec`) или CLI (`cmd/ctx`).
- Полная консолидация всех 56 неканонических capabilities за один проход (в рамках этого изменения консолидируется первая согласованная пачка; оставшиеся пачки выполняются итеративно по тому же процессу).
- Изменение архитектуры C4 в `openspec/architecture.yaml`.

# Design: openspec-archive-and-canonical-consolidation

## 1. Обзор и владение данными

Изменение затрагивает исключительно декларативные артефакты спецификаций в `openspec/`:
- `openspec/changes/<change>/` -> `openspec/changes/archive/YYYY-MM-DD-<change>/`
- `openspec/specs/<non-canonical>/spec.md` -> `openspec/specs/<canonical>/spec.md`
- `openspec/config.yaml` (очистка `canonical_capabilities` от grandfathered-исключений после архивации соответствующих изменений)

Никакие HTTP/MCP/wire-контракты, схемы PostgreSQL 17, OpenViking-интеграции и C3-границы `openspec/architecture.yaml` не изменяются. Граница OpenViking AGPL-3.0 сохраняется неизменной.

## 2. Архивация вмерженных изменений (22 кандидата)

Перед архивацией каждого из 22 каталогов в `openspec/changes/` проверяется наличие коммита реализации в истории `main` (`git log --oneline main`):

1. `api-wire-proposal-service-and-team-task-repo-id` (`6767832`)
2. `api-wire-proposal-service-http` (`df05e97`)
3. `auto-repo-id-cli-and-mcp` (`9c57ab7`)
4. `cli-atomic-checkpoint-and-finish` (`b0af101`)
5. `cli-canonical-taxonomy-and-brownfield-drafts` (`6c8eaec`)
6. `cli-consolidate-specs-audit` (`dbb509a`)
7. `daemon-driven-wakeup-and-local-mode` (`ad4c39b`)
8. `enforce-multirepo-entity-scoping` (проверить коммиты реализации в `main`)
9. `first-class-adr-entity` (проверить коммиты реализации в `main`)
10. `harness-auto-subagent-lease` (`2a8296f`)
11. `harness-fail-closed-production-writes` (`b0d977f`)
12. `jira-readonly-connector` (`364347a`)
13. `layered-context-graph-and-openviking-scoping` (`c46c1f4`)
14. `openviking-provenance-gate-and-bitemporal` (`26a6b77`)
15. `pg-listen-fanout-and-river-periodic` (`d89be19`)
16. `service-layer-and-river-periodic` (`0a751f5`)
17. `strict-sse-and-ui-repo-isolation` (`f37ff82`)
18. `ui-activity-hub-and-templui-cleanup` (`7d48ad7`)
19. `ui-inbox-templ-migration` (`ed801bf`)
20. `ui-thread-page-templ-migration` (`4c15757`)
21. `ui-token-bridge-and-nav-consolidation` (`fc077b9`)
22. `wire-layered-contextpack-and-adr-sync` (`c46c1f4`)

Если для изменения не подтвержден коммит реализации в `main`, оно НЕ архивируется и остается в `openspec/changes/` с пометкой в отчете.

При архивации:
- Дельты из `openspec/changes/<change>/specs/<capability>/spec.md` сливаются в базовые спецификации `openspec/specs/<canonical>/spec.md` (с маппингом 6 grandfathered-возможностей в их канонические домены, чтобы не плодить неканонические папки).
- Каталог изменения переносится в `openspec/changes/archive/YYYY-MM-DD-<change>/`.
- После архивации всех изменений, ссылавшихся на grandfathered-возможности, 6 временных записей удаляются из `openspec/config.yaml`.

## 3. Консолидация первой пачки неканонических capabilities

На старте `ctx agent spec audit` фиксирует:
- `Total capabilities: 67 (canonical: 11, non_canonical: 56)`
- `Total requirements: 270, scenarios: 521`

Первая пачка консолидации (16 неканонических capabilities -> 4 канонические цели):

| Неканоническая capability | Целевая каноническая capability |
|---|---|
| `spec-drift`, `diff-check`, `acceptance-gate`, `blind-review`, `review-verification` | `openspec-governance` |
| `architecture-check`, `c3-write-scope`, `c4-export-and-drift-gate`, `c4-multilang-c3-boundaries`, `c4-sdd-openspec-writescope-and-pack`, `multirepo-scoping-isolation` | `c4-architecture-and-multirepo` |
| `templ-migration`, `ui-v2-rewrite`, `ui-notification-center`, `polish-topnav-and-cmdk`, `global-repo-switcher-web-ui` | `web-ui-and-design-system` |

Правила переноса:
1. Каждый блок `### Requirement:` и все его `#### Scenario:` переносятся в секцию `## Requirements` целевого файла `openspec/specs/<canonical>/spec.md`.
2. Если заголовок требования конфликтует с уже существующим в целевом файле, сохраняются оба требования с уточнением заголовка (или объединяются без потери сценариев).
3. После переноса исходный каталог `openspec/specs/<non-canonical>/` удаляется.
4. Запускаются `ctx agent spec validate` и `ctx agent spec audit`: проверяется, что `non_canonical` уменьшился ровно на число консолидированных папок (с 56 до 40), а общее число требований и сценариев сохранено.

## 4. Безопасность и обработка ошибок

- При любой ошибке валидации (`ctx agent spec validate`) слияние считается неуспешным и исправляется до коммита.
- Операции выполняются только внутри `openspec/` в изолированном worktree; файлы вне `openspec/` не модифицируются.

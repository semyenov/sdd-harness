# Capability: openspec-governance

## MODIFIED Requirements

### Requirement: Канонический каталог 11 доменных возможностей и запрет одноразовых папок
Все новые функции, исправления багов и рефакторинги MUST оформляться как дельта-спецификации (`## ADDED Requirements`, `## MODIFIED Requirements`, `## REMOVED Requirements`) к одной или нескольким из 11 канонических доменных возможностей в `openspec/specs/`:
- `ctx-cli-and-home`
- `harness-daemon-and-hooks`
- `team-hub-and-auth`
- `tasks-and-agent-mail`
- `action-pages`
- `web-ui-and-design-system`
- `openviking-and-context-pack`
- `sources-and-personal-connectors`
- `c4-architecture-and-multirepo`
- `security-and-audit`
- `openspec-governance`

Авторы MUST NOT создавать в `openspec/specs/` одноразовые каталоги возможностей вида `fix-*`, `refactor-*` или каталоги под отдельные тикеты. Введение новой корневой возможности в `openspec/specs/` MAY выполняться только для принципиально нового архитектурного домена с явным обоснованием в `proposal.md`.

#### Scenario: Багфикс или улучшение применяет дельту к канонической возможности
- **GIVEN** задача по исправлению поведения публикации OpenViking или рефакторингу CLI
- **WHEN** автор создает изменение в `openspec/changes/<change>/`
- **THEN** дельта размещается в `openspec/changes/<change>/specs/openviking-and-context-pack/spec.md` (или `ctx-cli-and-home/spec.md`) с секциями `MODIFIED`/`ADDED`/`REMOVED`
- **AND** после архивации в `openspec/specs/` обновляется каноническая спецификация без появления новой папки `fix-*` или `refactor-*`

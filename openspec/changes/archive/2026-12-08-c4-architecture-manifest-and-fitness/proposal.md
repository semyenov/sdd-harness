---
wave: 1
depends_on: []
owned_paths:
  - internal/openspec/
  - openspec/architecture.yaml
  - cmd/ctx/
---

# Proposal: Исполняемый манифест C4-архитектуры и C3 фитнес-функция (`c4-architecture-manifest-and-fitness`)

## Why

Утвержденные ADR (`01-исполняемая-c4-архитектура.md` и `03-архитектурная-модель-муль.md`) требуют машинно проверяемую архитектуру (Architecture-as-Code) для полиглотного мульти-репозиторного воркспейса (`~/Alfa/work`: Go, JVM + ArchUnit, TS, Python Airflow, Helm/Kafka, схемы `ri-schemas`, библиотеки `ri-libs`). Без исполняемой C3-проверки инварианты слоев (`cmd/harness-hook` stdlib-only, изоляция `internal/security`, `internal/gitops`, `internal/web`, запрет `control-plane`/`api` -> `internal/harness`) держатся только на ручном ревью.

## What Changes

С учетом архитектурного ревью Codex (`gpt-6.2-astra`):
1. В `internal/openspec/architecture.go` реализовать схему, парсер, валидатор и канонический SHA-256 (`CanonicalArchitectureSHA256`) для единого манифеста `openspec/architecture.yaml`:
   - Канонический `repo_id` + нормализатор `NormalizeRemoteURL` (убирает userinfo из URL, схему `ssh://`/`https://`, `git@`, хост и `.git` — 7 клонов `ri-adapter-bki-formats-*` схлопываются в один `repo_id`, а `ri-adapter-bki-formats-deploy` остается отдельным).
   - `default_branch` (явный или через `origin/HEAD`), `kind` (`service | library | schemas | web | dag | infra | docs | platform`), `stack` (`go | jvm | ts | python | infra | docs`), `remote_urls[]`.
   - `c1` (system, external_actors, external_systems), `containers[]` (C2: `id`, `kind`, `stack`, `maintainers`, `exposes[]` с `slug`/`kind`, `depends_on[]` с `provider_repo_id`/`contract_slug`/`pinned_sha256` на `approved_sha256`), `components[]` (C3: `id`, `packages[]`, `allowed_imports[]`, `stdlib_only`).
2. В `internal/openspec/arch_fitness.go` реализовать детерминированную C3 фитнес-функцию для `stack=go`:
   - `allowed_imports`: проверка прямых внутренних импортов через `go list -json ./...` (внутри своего компонента разрешено; межкомпонентные — только по белому списку).
   - `stdlib_only: true`: проверка **транзитивного замыкания** через `go list -deps -json` (защищает `cmd/harness-hook` даже от транзитивных зависимостей внутри адаптеров).
   - Fail-closed на ошибки загрузки графа, пакет без компонента (`uncovered`) и пакет в двух компонентах (`overlap`).
   - Для не-Go стеков (`jvm`, `ts`, `python`, `infra`, `docs`) явно разделять результат: `manifest_valid=true`, `c3_status="skipped_non_go"` (не путать валидность YAML с проверкой C3).
3. Добавить CLI-команды `ctx agent arch init` (генерация базового `openspec/architecture.yaml` из структуры пакетов и `git remote`) и `ctx agent arch check` (`--dir`, `--json`), а также интегрировать C3-проверку в `ctx agent check` (если `openspec/architecture.yaml` присутствует).
4. Добавить реальный `openspec/architecture.yaml` для самого `sdd-harness` с описанием 4 C2-контейнеров (`control-plane`, `ctx`, `harnessd`, `harness-hook`) и всех C3-компонентов + инвариантов слоев.

## Boundaries & Constraints

- **Always:** использовать нативный `go list` через `os/exec` с явными срезами аргументов; никогда не логировать учетные данные из `remote_urls`; если `openspec/architecture.yaml` отсутствует в чужом репо, `ctx agent check` не должен падать.
- **Ask First:** изменение структуры `openspec/architecture.yaml` после публикации v1.
- **Never:** не описывать C4 (Code) вручную и не ослаблять `stdlib_only` для `cmd/harness-hook`.

## Non-Goals

- Автоматический запуск JVM ArchUnit или ESLint внутри `ctx agent arch check` (планируется отдельным адаптером позже).
- Визуализация `/architecture` в Веб-UI (Волна C).

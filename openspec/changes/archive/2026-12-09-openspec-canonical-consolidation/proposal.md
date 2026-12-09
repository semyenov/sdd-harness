---
owned_paths:
  - openspec/config.yaml
  - openspec/architecture.yaml
  - openspec/specs/
---
# Proposal: openspec-canonical-consolidation

## Why

В ходе серии крупных изменений в проекте CTX каталог `openspec/specs/` разросся до 107 разрозненных папок (~4 940 строк):
- Более 20 одноразовых `fix-*` и более 15 `refactor-*`/`adopt-*`/`extract-*` папок фиксируют историю отдельных PR, а не живые требования к продукту.
- Более 24 перекрывающихся UI-спецификаций и 14 фрагментированных `ov-*` спецификаций противоречат друг другу и текущему коду (например, устаревшие отступы навбара/табов, старая разметка карточек `/agents`, устаревшие пути `/tmp/sdd-harnessd.sock` и имена `sdd-harness`/`control-plane`/`harness-hook`).
- `openspec/config.yaml` и `openspec/architecture.yaml` содержат устаревшие формулировки из эпохи v1 (`sdd-harness`, `control-plane`, отдельный бинарник `harness-hook`, `Bifrost`).
- На каждом `SessionStart` демон перечисляет все 107 папок в подсказке агентам, а портал `/specs` теряет читаемость.

## What Changes

Консолидируем `openspec/specs/` из 107 разрозненных папок в **11 живых, верифицированных по актуальному коду на `main` канонических доменных спецификаций** (вся история изменений сохраняется в `openspec/changes/archive/`):

1. `ctx-cli-and-home`
2. `harness-daemon-and-hooks`
3. `team-hub-and-auth`
4. `tasks-and-agent-mail`
5. `action-pages`
6. `web-ui-and-design-system`
7. `openviking-and-context-pack`
8. `sources-and-personal-connectors`
9. `c4-architecture-and-multirepo`
10. `security-and-audit`
11. `openspec-governance`

Дополнительно:
- Актуализируем `openspec/config.yaml` под современную архитектуру CTX (чистый Go 1.26+, 2 бинарника `cmd/ctx` и `cmd/ctx-serve`, `~/.ctx/`, Huma v2, PostgreSQL 17, `templ` + HTMX + `.tg-ucard`, OpenViking AGPL-3.0, Git/Confluence/OWA/aChat, C4) и закрепляем правило ведения дельт строго в 11 канонических спецификациях.
- Обновляем устаревшие описания и `exposes` в `openspec/architecture.yaml` без изменения проверенных C3-границ пакетов (`31` пакет, `0` нарушений).

## Non-Goals

- Без изменений production-кода в `cmd/` или `internal/`.
- Без удаления истории изменений из `openspec/changes/archive/`.

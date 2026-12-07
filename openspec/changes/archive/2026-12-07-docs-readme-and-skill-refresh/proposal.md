# Proposal: Актуализация `README.md` и `.agents/skills/sdd-harness/SKILL.md`

## Why

За последние изменения в `main` добавились ключевые возможности Web UI (версионированные ассеты `/assets/*`, мягкий SSE, индикатор `#tg-htmx-bar`, кнопка «Выйти», фильтры и поиск на `/tasks`/`/proposals`/`/specs`, мобильный TOC + scrollspy, множественные `annotations[]`, копируемый ключ и diff требований на `/r/{id}`, автозакрытие устаревших `spec_approve`), а также новые команды и гарантии CLI/`harnessd` (`ctx agent merge-sync`, семантический 3-way merge `openspec/specs/*/spec.md`, `lease takeover` без `cli-*`, изоляция read-only вызовов от audit-маркеров). Текущие `README.md` и `.agents/skills/sdd-harness/SKILL.md` отстают от фактического состояния репозитория (в `README.md` даже упоминается устаревшая ветка `feat/team-task-chat-workflow`).

## What Changes

- Обновить `README.md`:
  - заменить упоминание устаревшей ветки `feat/team-task-chat-workflow` на `main` и `make install-local`;
  - задокументировать цели `make up-full-fast`, `make reload-cp`, `make install-local`;
  - обновить раздел «Повседневный интерфейс: Go SSR портал и CLI `ctx`» (все новые страницы и UX-возможности портала, полная карта команд `ctx agent ...`, включая `merge-sync`, `checkpoint`, `log`, `propose`, `wave`, `lease`, `handoff`, `maintainers`, `audit`, семантический 3-way merge OpenSpec и read-only audit isolation).
- Обновить `.agents/skills/sdd-harness/SKILL.md`:
  - дополнить список команд `ctx agent ...` командой `ctx agent merge-sync --dir <wt> [--base <ref>] [--continue|--abort]` и актуализировать описание `ctx agent lease takeover` / `finish --merge` (семантический 3-way merge `openspec/specs/*/spec.md`).

## Boundaries & Constraints

- **Always:**
  - Описывать только реально существующие команды, маршруты и поведение в `main`.
  - Использовать обычную клавиатурную пунктуацию без декоративных символов и без упоминания секретов/токенов.
- **Ask First:**
  - Изменение production-кода (`cmd/`, `internal/`) -- строго вне области этой задачи.
- **Never:**
  - Не добавлять вымышленные флаги, маршруты или несуществующие `make`-цели.

## Non-Goals

- Изменение Go-кода, шаблонов HTML/CSS/JS или конфигурации Docker.

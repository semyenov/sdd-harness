## ADDED Requirements

### Requirement: Актуальная документация Web UI, `ctx agent merge-sync` и команд `Makefile` в `README.md` и `SKILL.md`
When contributors consult `README.md` or `.agents/skills/sdd-harness/SKILL.md`, the documentation SHALL accurately list the current Go SSR portal capabilities, `make` targets (`up-local`, `up-full-fast`, `reload-cp`, `install-local`), and `ctx agent` commands including `merge-sync`, `lease`, and semantic 3-way OpenSpec spec merging without referencing obsolete branches.

#### Scenario: `README.md` отражает актуальный Go SSR портал, `make`-цели и `ctx agent merge-sync`
- **GIVEN** разработчик открывает `README.md` в корне репозитория
- **WHEN** он читает разделы подключения команды, локального стенда и повседневного интерфейса
- **THEN** в `README.md` отсутствует устаревшая ветка `feat/team-task-chat-workflow`, указаны `make install-local` / `make reload-cp` / `make up-full-fast`, описаны актуальные возможности Go SSR портала (`/inbox`, `/tasks`, `/proposals`, `/specs`, `/events`, `/s/{slug}`, `/t/{id}`, `/p/{id}`, `/r/{id}`, `/assets/*`, кнопка «Выйти») и команда `ctx agent merge-sync`

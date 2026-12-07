# Tasks: docs-readme-and-skill-refresh

- [x] **1.1 Обновить `README.md`** -- убрать упоминание устаревшей ветки `feat/team-task-chat-workflow`, добавить `make up-full-fast` / `make reload-cp` / `make install-local`, актуализировать описание Go SSR портала и команд `ctx agent ...` (включая `merge-sync` и 3-way merge OpenSpec).
- [x] **1.2 Обновить `.agents/skills/sdd-harness/SKILL.md`** -- добавить `ctx agent merge-sync` и уточнить поведение `lease takeover` и семантического 3-way merge в `finish --merge`.
- [x] **1.3 Проверить документацию и валидацию OpenSpec** -- сверить команды с `Makefile` и `cmd/ctx/agent_cmd.go`, выполнить `git diff --check` и `ctx agent spec validate --dir <wt> --change docs-readme-and-skill-refresh`.

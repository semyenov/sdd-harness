# Возможность: tui-cli

## MODIFIED Requirements

### Requirement: Единая финализация задачи командой `ctx agent finish`
Команда `ctx agent finish <slug> --dir <wt> [--commit "<сообщение>"] [--path <путь>...] [--merge] [--cleanup] [--no-sync]` SHALL проверять отсутствие неразрешенного `LOCAL SPEC CHANGED` в фазах `implement` и `review` (отклоняя финализацию до `ctx agent spec repin`), выполнять архивацию и валидацию OpenSpec (если изменение еще не заархивировано), при `--commit` безопасно индексировать проверенные пути без `git add -A` и создавать коммит в ветке фичи, а при `--merge` -- безопасно сливать чистую ветку в чистый основной worktree, запускать `POST /api/v1/sources/sync` и обновление `.context/` основного worktree, и при `--cleanup` -- удалять чистый связанный worktree и слитую ветку.

#### Scenario: ctx agent finish блокируется при неразрешенном LOCAL SPEC CHANGED в implement и review
- **GIVEN** worktree в фазе `implement` или `review`, где `openspec/changes/demo/specs/demo/spec.md` изменен относительно `SpecSHA256`
- **WHEN** запускается `ctx agent finish demo --dir <wt>`
- **THEN** команда завершается ошибкой с указанием `ctx agent spec repin`, не выполняя архивацию и коммит

#### Scenario: Единый цикл финализации из фазы review с архивацией, коммитом и слиянием
- **GIVEN** связанный worktree на ветке `feat/demo` в фазе `review` с измененным кодом, валидным изменением OpenSpec `demo`, untracked-артефактами `.ctx/`/`.context/` и чистым основным worktree на `main`
- **WHEN** запускается `ctx agent finish demo --dir <wt> --commit "feat(demo): завершить фичу" --merge --cleanup`
- **THEN** изменение архивируется и валидируется, все неслужебные файлы (включая архив и обновленный `openspec/specs/`) индексируются точными путями и коммитятся без `.ctx/`/`.context/`, ветка сливается в `main`, запускается `POST /api/v1/sources/sync`, а связанный worktree удаляется

#### Scenario: Восстановление уже заархивированного worktree в фазе spec через ctx agent finish --commit --merge
- **GIVEN** связанный worktree на ветке `feat/demo`, где изменение `demo` уже перенесено в `openspec/changes/archive/`, сессия сброшена в `phase=spec`, а изменения и архив еще не закоммичены
- **WHEN** запускается `ctx agent finish demo --dir <wt> --commit "feat(demo): зафиксировать изменения" --merge --cleanup`
- **THEN** `PreToolUse` разрешает чистую команду `ctx agent finish` (продолжая блокировать сырые `git add`/`git commit`), команда фиксирует проверенные файлы и завершает слияние в `main`

## ADDED Requirements

### Requirement: Безопасность путей, фаз и секретов при коммите в `ctx agent finish`
При использовании `--commit` (и опциональных `--path`) `ctxclient.FinishChange` SHALL проверять все ограничения fail-closed до изменения состояния репозитория и SHALL запрещать:
- коммит незаархивированного активного изменения OpenSpec из фазы `spec`;
- передачу `--path` без непустого `--commit`;
- пути вне границ worktree, `.` или каталоги, содержащие запрещенные файлы;
- индексацию или коммит (включая уже проиндексированные файлы) служебных артефактов harness (`.ctx/`, `.context/`, `.worktrees/`, `.agents/hooks.json`, `.agents/mcp_config.json`, `.codex/`, `.pi-go/`) и чувствительных файлов (`.env`, `.env.*` кроме `.env.example`, `*.pem`, `*.key`, `id_rsa`, `id_ed25519`, `credentials.json`).

#### Scenario: Отказ при попытке коммита незаархивированного изменения из фазы spec
- **GIVEN** worktree в фазе `spec` с активным неархивированным изменением `openspec/changes/demo/`
- **WHEN** запускается `ctx agent finish demo --dir <wt> --commit "feat: bypass"`
- **THEN** команда завершается ошибкой о запрете коммита незаархивированного изменения из фазы `spec`, оставляя `openspec/changes/demo/` нетронутым и не создавая коммит

#### Scenario: Отказ при наличии секрета или служебного артефакта harness в --path, рабочем дереве или индексе
- **GIVEN** worktree в фазе `review` с файлом `.env` (или `.agents/hooks.json` в `--path` / индексе git)
- **WHEN** запускается `ctx agent finish demo --dir <wt> --commit "feat: demo"` (или с `--path .agents`)
- **THEN** команда завершается fail-closed ошибкой с указанием запрещенного пути, не создавая коммит

#### Scenario: Точный коммит по флагам --path без захвата посторонних файлов
- **GIVEN** worktree на ветке `feat/demo` с заархивированным изменением `demo` и двумя измененными файлами `a.txt` и `b.txt`
- **WHEN** запускается `ctx agent finish demo --dir <wt> --commit "feat(demo): add a" --path a.txt`
- **THEN** коммит включает только `a.txt`, а `b.txt` остается незакоммиченным в рабочем дереве

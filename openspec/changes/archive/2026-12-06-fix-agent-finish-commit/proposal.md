# Изменение: Безопасный коммит проверенных файлов в `ctx agent finish`

## Why
Сейчас финализация задачи под управлением `harnessd` попадает в тупик:
1. `ctx agent finish <slug> --dir <wt>` архивирует изменение OpenSpec и через `ClearArchivedSpecBinding` немедленно переводит worktree в `phase=spec`, очищая `SpecSlug`.
2. `PolicyEngine` в фазах `spec` и `review` запрещает любые мутирующие shell-команды (включая `git add` и `git commit`), разрешая только чистые команды `ctx agent ...`.
3. `ctx agent finish <slug> --dir <wt> --merge` отказывается сливать ветку при наличии незакоммиченных файлов и предлагает выполнить `git add`/`git commit`, которые уже заблокированы `PreToolUse`.

Кроме того, проверка `LOCAL SPEC CHANGED` в `FinishChange` сейчас выполняется только для `phase=implement`, пропуская расхождение спецификации при вызове финализации из `phase=review`.

## What Changes
- Добавить в `ctxclient.FinishChangeOptions` и `ctxclient.FinishChangeResult` контролируемый шаг коммита (`CommitMessage`, `CommitPaths`, `Committed`, `CommitSHA`, `CommittedPaths`).
- Добавить флаги `--commit "<сообщение>"` и повторяемый `--path <путь>` в `ctx agent finish` (и прокинуть их в `ctx done`).
- Реализовать fail-closed валидацию путей перед индексацией и коммитом:
  - запрет на коммит из `phase=spec` для еще не заархивированного изменения OpenSpec (при сохранении возможности финализировать уже заархивированные worktree и архивировать без `--commit`);
  - расширение проверки `LOCAL SPEC CHANGED` на фазы `implement` и `review`;
  - запрет индексации и коммита служебных артефактов harness (`.ctx/`, `.context/`, `.worktrees/`, `.agents/hooks.json`, `.agents/mcp_config.json`, `.codex/`, `.pi-go/`) и чувствительных файлов (`.env`, `.env.*` кроме `.env.example`, `*.pem`, `*.key`, `id_rsa`, `id_ed25519`, `credentials.json`), включая уже проиндексированные файлы и каталоги в `--path`;
  - единая фильтрация untracked-артефактов harness в проверках чистоты worktree и явная индексация через `git --literal-pathspecs add -- <exact-paths...>` без `git add -A`/`git add .`.
- Обновить текст ошибки `--merge` при грязном worktree, чтобы направлять агента на `ctx agent finish ... --commit ... --merge`, и обновить навык `.agents/skills/sdd-harness/` (`SKILL.md`, `step-05-finalize-and-sync.md`).
- Добавить юнит-, CLI- и `PolicyEngine`-тесты, покрывающие полный цикл `review`/`spec (archived)` -> `ctx agent finish --commit --merge --cleanup` и негативные сценарии безопасности.

## Boundaries & Constraints
- **Always:**
  - Индексировать только явные проверенные пути через `git --literal-pathspecs add -- <paths...>`; никогда не вызывать `git add -A` или `git add .` внутри `FinishChange`.
  - Валидировать параметры `--commit`/`--path`, фазу и `LOCAL SPEC CHANGED` до модификации рабочего дерева (архивации/индексации).
  - Проверять уже проиндексированные (`Staged`) файлы на отсутствие артефактов harness и секретов перед вызовом `git commit`.
  - Сохранять обратную совместимость `ctx agent finish` и `ctx done` без флага `--commit`.
- **Ask First:**
  - Изменение правил `PolicyEngine` (ослабление запрета shell-команд в фазах `spec`/`review`) вместо использования чистой команды `ctx agent finish`.
  - Добавление `git push` или автоматического разрешения merge-конфликтов внутрь `ctx agent finish`.
- **Never:**
  - Не разрешать сырые `git add`/`git commit` в фазах `spec` и `review` в `PolicyEngine`.
  - Не коммитить `.ctx/`, `.context/`, `.worktrees/`, `.agents/hooks.json`, `.agents/mcp_config.json`, `.codex/`, `.pi-go/` и чувствительные файлы.
  - Не ослаблять защиту от коммита незаархивированного изменения напрямую из `phase=spec`.

## Non-Goals
- Автоматическое разрешение git merge-конфликтов при слиянии нескольких параллельных веток.
- Выполнение `git push` из `ctx agent finish`.
- Изменение формата `openspec/changes/archive/` или логики `ClearArchivedSpecBinding`.

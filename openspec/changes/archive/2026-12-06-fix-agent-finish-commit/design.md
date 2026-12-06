# Проектирование: Безопасный коммит в `ctx agent finish`

## Architecture
Финализация `FinishChange` в `internal/ctxclient/agent_ops.go` остается единственной точкой оркестрации для `ctx agent finish` и `ctx done` и выполняется в следующей fail-closed последовательности:

1. **Предварительная валидация (до любых изменений на диске):**
   - Проверка имени изменения `change`: запрет пустого значения, `.`, `..`, `archive` и разделителей пути (`/`/`\`).
   - Проверка согласованности флагов коммита: если заданы `CommitPaths` без непустого `CommitMessage`, или `CommitMessage` состоит только из пробелов — возврат ошибки.
   - Если `CommitMessage != ""`, проверка текущей ветки (`GitCurrentBranch`) — запрет detached `HEAD`.
   - Если заданы `CommitPaths`, проверка каждого пути функцией `validateFinishCommitPath(absDir, rawPath)`:
     - запрет пустого пути, `.`, абсолютного пути вне `absDir`, выхода через `..` или симлинк (включая битые/висячие симлинки) за пределы `absDir`;
     - регистронезависимая проверка на артефакты harness (`isHarnessArtifactPath`, включая любой сегмент `.git`) и чувствительные файлы (`isSensitiveCommitPath`) как для самого пути симлинка, так и для его разрешенной цели, с сохранением исходного пути симлинка в `explicitPaths`;
     - если путь (или цель симлинка) указывает на каталог, рекурсивная проверка его содержимого на диске (включая цели вложенных симлинков) и записей `GitStatus` под этим префиксом — при обнаружении запрещенного файла возврат ошибки.
   - Загрузка `SessionBinding`: fail-closed на любой ошибке чтения/парсинга (кроме `os.IsNotExist`).
   - Определение состояния изменения OpenSpec (`activeDir` vs `isArchivedLocalOpenSpec` со строгим совпадением `slug` или `YYYY-MM-DD-<slug>`):
     - если активное изменение существует и `sess != nil`:
       - если `CommitMessage != ""` и `sess.Phase == contracts.PhaseSpec` — отказ;
       - если `sess.Phase` в `{PhaseImplement, PhaseReview}` и `sess.SpecID == ""` и `sess.SpecSlug == change` и `sess.SpecSHA256 != ""` — проверка `LOCAL SPEC CHANGED` против `openspec.ChangeSpecBundle`.
     - если изменение уже архивировано (`isActive == false`) и `CommitMessage != ""`:
       - отказ, если в worktree в `phase=spec` еще есть активное неархивированное изменение OpenSpec или неснятая `sess.SpecSlug`;
       - отказ, если архив `openspec/changes/archive/*-<change>` не был создан в текущем worktree/ветке (защита от обхода `phase=spec` через старый исторический slug из `main`).
   - Предпроверка git-состояния до архивации (`preflightFinishCommit`):
     - отказ при наличии неразрешенных merge-конфликтов (`UU`, `AA`, `DD`, `AU`, `UA`, `DU`, `UD`);
     - отказ при наличии запрещенных артефактов harness или секретов в индексе (`Staged`) или в целевом множестве файлов;
     - при `opts.Merge`: предварительная проверка целевого основного worktree (`mainRoot != absDir`, `mainBranch` в `{main, master}`, чистый `mainRoot`), а также отказ, если `explicitPaths` оставит незакоммиченные неслужебные файлы (или архив от `isActive`).

2. **Архивация и валидация OpenSpec (если еще не заархивировано):**
   - Вызов `ArchiveChange` (с `NoSync: opts.Merge || opts.NoSync`) и `openspec.ValidateAllActive(absDir)`.
   - Если изменение уже в `openspec/changes/archive/YYYY-MM-DD-<change>`, устанавливается `res.AlreadyArchive = true`.

3. **Контролируемый коммит (если `strings.TrimSpace(opts.CommitMessage) != ""`):**
   - Снятие `GitStatus(ctx, absDir)` без `strings.TrimSpace` на путях из `-z`.
   - Повторная проверка отсутствия unmerged-конфликтов и запрещенных файлов в индексе и рабочем дереве.
   - Определение списка путей к индексации:
     - **Режим явных `--path`:** в `git --literal-pathspecs add --` передаются только записи с `Unstaged || Untracked` (уже проиндексированные `D ` и `R ` не ломаются); для `R ` требуется совпадение обоих путей (`OrigPath` и `Path`), для `C ` проверяется только `Path`; коммит выполняется через `git --literal-pathspecs commit -m <msg> -- <commitPaths...>`.
     - **Режим автосбора (без `--path`):** берутся все записи `GitStatus` после отбрасывания untracked-артефактов harness; в `git --literal-pathspecs add --` передаются записи с `Unstaged || Untracked`; если после индексации (например, `AD`) индекс стал пустым и `opts.Merge == true` — идемпотентный пропуск коммита.
   - `res.CommittedPaths` берется из фактического списка файлов созданного коммита (`git diff-tree --no-commit-id --name-only -r --root -z HEAD`).
   - При ошибках после начала мутаций (архивации/коммита) `FinishChange` возвращает частичный `res, err`.

4. **Слияние, синхронизация и очистка (при `opts.Merge`):**
   - Проверка чистоты worktree через `filterUntrackedHarnessDirs` (регистронезависимая фильтрация untracked `.ctx/`, `.context/`, `.worktrees/`, `.agents/hooks.json`, `.agents/mcp_config.json`, `.codex/`, `.pi-go/`).
   - При наличии незакоммиченных файлов ошибка указывает на `ctx agent finish <slug> --dir <wt> --commit "<сообщение>" --merge`.
   - Далее: `git merge --no-edit <branch>` в чистый основной worktree (`main`/`master`), `SyncSources` + `SyncWorktreeContext`, опциональный `Cleanup`.

## Code Map
- `internal/ctxclient/agent_ops.go` — расширение `FinishChangeOptions`, `FinishChangeResult`, `FinishChange`, `filterUntrackedHarnessDirs`, helper-функции валидации имен/путей/симлинков/конфликтов, предпроверки merge и безопасного коммита.
- `internal/ctxclient/worktree.go` — строгое сопоставление `YYYY-MM-DD-<slug>` в `isArchivedLocalOpenSpec`.
- `cmd/ctx/agent_cmd.go` — флаги `--commit` и `--path` (`sep:"none"`) в `AgentFinishCmd`, вывод хеша коммита и диагностика частичного результата при ошибке.
- `cmd/ctx/human_cmd.go` — проброс `--commit` и `--path` (`sep:"none"`) в `DoneCmd`.
- `internal/ctxclient/agent_ops_test.go` — юнит-тесты `FinishChange` для позитивных и fail-closed сценариев (включая симлинки, регистр, unmerged-конфликты, `D `/`R `/`C `, исторический slug, preflight merge).
- `cmd/ctx/main_test.go` — CLI-тесты `ctx agent finish --commit [--path ...] --merge --cleanup` и `ctx done --commit --path` (включая пути с запятыми и `--json`).
- `internal/harness/harness_test.go` — тест `PolicyEngine`/`PreToolUse`: `ctx agent finish ... --commit ... --merge --cleanup` разрешается в `phase=spec` и `phase=review`, тогда как сырые `git add`/`git commit` по-прежнему блокируются.
- `.agents/skills/sdd-harness/SKILL.md` и `.agents/skills/sdd-harness/step-05-finalize-and-sync.md` — обновление инструкции финализации на использование `ctx agent finish ... --commit ...`.

## Spec Change Log
- **2026-12-06 (review loop 1):**
  - **Триггер:** находки Blind Hunter + Edge Case Hunter (обход `phase=spec` через исторический slug в `archive/`, тихая фиксация unmerged-конфликтов `UU`/`AA`/`DD`, обходы валидации симлинков и регистра на macOS, сбои на `D `/`R `/`C ` и пробелах в путях, поздний preflight `--merge`, потеря частичного `res`, сплит `--path` по запятой в Kong).
  - **Что изменено:** усилена предварительная валидация (`change`, `LoadSessionBinding` fail-closed, проверка принадлежности архива текущей ветке/worktree, `YYYY-MM-DD-<slug>`, запрет unmerged-конфликтов, preflight `--merge` и `--path` до архивации, корректный обход симлинков через `os.Lstat`/`os.Readlink`, регистронезависимая `isHarnessArtifactPath` + сегмент `.git`, точный коммит без `TrimSpace` с обработкой `D `/`R `/`C ` и чтением `CommittedPaths` из `git diff-tree`, `sep:"none"` в Kong).
  - **Чего избегаем:** обхода `phase=spec` через старый архивный slug, случайного коммита маркеров конфликта, симлинков за worktree/к секретам, мутации worktree до проверимых ошибок `--merge`.
  - **KEEP:** не ослаблять `PolicyEngine` для сырых `git add`/`git commit`; сохранять обратную совместимость `ctx agent finish`/`ctx done` без `--commit`; сохранять `LOCAL SPEC CHANGED` для `implement` и `review`; использовать только `git --literal-pathspecs add -- <exact-paths...>` без `git add -A`.

## Review Triage Log
- **2026-12-06 (iteration 1, Blind Hunter + Edge Case Hunter):** `intent_gap=0`, `bad_spec=5` (high=5: bypass `phase=spec` via historical archive slug & corrupt session; unmerged conflicts `UU`/`AA`/`DD` committed; merge/path preflight after archive & nil `res`; symlink boundary/target/rewriting bugs; git `D `/`R `/`C `/`AD`/whitespace handling), `patch=3` (high=1: case-insensitive `isHarnessArtifactPath` + nested `.git`; medium=2: Kong `sep:"none"` on `--path`, expanded tests), `defer=2` (medium=1: pre-existing `isExemptCtxAgentCall` in `internal/harness/engine.go:197-248` exempting mutating `ctx agent finish` from `AuditSpool`; low=1: pre-existing `PolicyEngine` keyword/newline regex ordering in `internal/harness/policy.go:56,184-207`), `reject=0`. `addressed_findings`: all 5 `bad_spec` + all 3 `patch`.

## Verification Strategy
- `go test -race ./internal/ctxclient ./cmd/ctx ./internal/harness` — целевые проверки коммита, валидации путей/секретов, `LOCAL SPEC CHANGED` в `review`, `PolicyEngine` и end-to-end CLI-финализации.
- `ctx agent check --dir <wt>` (`go vet ./...`, `go test ./...`) и `ctx agent spec validate --dir <wt> --change fix-agent-finish-commit`.
- `make check` (`go vet`, `go test -race ./...`, `spec-validate`, `opentui-test`, `web-test`) перед завершением.

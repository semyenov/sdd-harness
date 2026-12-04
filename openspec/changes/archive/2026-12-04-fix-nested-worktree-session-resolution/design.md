# Дизайн: разрешение вложенных worktree в Engine

## 1. Поиск ближайшего `.context/session.json`

В `internal/harness/engine.go` добавляется `findNearestSessionRoot(dir string) string`, поднимающаяся вверх от `canonicalDir(dir)` до корня ФС в поисках `.context/session.json`.
`resolveSession(cwd, sessionID)`:
1. Вычисляет `key := canonicalDir(cwd)`.
2. Ищет `nearest := findNearestSessionRoot(key)`:
   - если найден: возвращает кэшированную запись `e.sessions[nearest]` (после `refreshSessionFromDisk`) или загружает `loadSessionFile(nearest)` и кэширует по ключу `nearest`.
3. Если `.context/session.json` не найден вверх по дереву:
   - проверяет точное совпадение `e.sessions[key]`, затем самый длинный родительский префикс в `e.sessions`;
   - иначе создает безопасную сессию `PhaseReview` (только чтение).
4. `refreshSessionFromDisk` обновляет `SessionID`, если прежняя сессия была временной (`ActorID == "unknown"`).

## 2. Целевой вложенный worktree на PreToolUse и PostToolUse

В `Engine.Handle` перед вызовом `resolveSession`:
- для событий `EventPreTool` и `EventPostTool`, если у вызова есть путь `rawPath := extractPath(req.ToolArgs)`:
  - проверяется, что разрешенный путь находится внутри `canonicalDir(req.CWD)` (граница не расширяется!);
  - если вверх от каталога этого файла (не выходя выше `canonicalDir(req.CWD)`) найден вложенный корень с собственным `.context/session.json` (`nestedRoot != canonicalDir(req.CWD)`), сессия разрешается для `nestedRoot`.
- Таким образом:
  - запись `<repo>/.worktrees/feat-x/openspec/changes/x/proposal.md` в `phase=spec` дает `rel_path = openspec/changes/x/proposal.md` -> разрешена;
  - запись `<repo>/.worktrees/feat-x/internal/a.go` в `phase=spec` дает `rel_path = internal/a.go` -> запрещена политикой `spec`;
  - запись вне `<repo>` по-прежнему блокируется как `path boundary violation`.

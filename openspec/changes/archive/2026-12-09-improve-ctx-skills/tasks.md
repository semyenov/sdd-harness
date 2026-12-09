# Tasks: improve-ctx-skills

- [x] 1. Оптимизировать и актуализировать `.agents/skills/sdd-harness/SKILL.md` (бренд CTX / CTX Hub / CTX Daemon, peer consult `--to-worktree`/`--to-session`/`list`, `ctx agent arch check`, `ctx repo sync`, `ctx notify test`, `ctx apply`, правила параллельной работы и субагентов, компактная структура).
- [x] 2. Актуализировать `.agents/skills/sdd-harness/step-01-brief-and-route.md`..`step-05-finalize-and-sync.md` (терминология CTX / CTX Hub, `ctx agent arch check`, peer consult, `ctx repo sync`/`ctx apply`, правила `phase=review` и `page wait`).
- [x] 3. Актуализировать `.agents/skills/sdd-verify/SKILL.md` и `.agents/skills/openspec-workflow/SKILL.md` (убрать устаревший `./cmd/harness-hook`, добавить `ctx agent arch check`, `.ctx/`, `ctx agent spec validate`/`finish`, бренд CTX / CTX Hub).
- [x] 4. Проверить отсутствие устаревших ссылок в `.agents/skills/`, прогнать `go test -race ./internal/ctxclient/... ./internal/harness/...` и `ctx agent spec validate --change improve-ctx-skills`.

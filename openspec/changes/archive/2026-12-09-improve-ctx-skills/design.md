# Design: improve-ctx-skills

## Scope & Compatibility

- Имена каталогов и YAML `name:` (`sdd-harness`, `sdd-verify`, `openspec-workflow`), а также имена микрофайлов `step-01-brief-and-route.md`, `step-02-spec.md`, `step-03-implement.md`, `step-04-review.md`, `step-05-finalize-and-sync.md`, `step-oneshot.md`, `team-task-chat.md` остаются неизменными, т.к. на них завязаны `internal/harness/engine_guidance.go`, `embed` и тесты `ctxclient/setup_test.go`.
- Все 3 навыка приводятся к единой терминологии **CTX / CTX Hub / CTX Daemon (`ctx daemon`) / CTX Hook (`ctx hook`)** и актуальному набору команд `ctx agent ...`.
- Все правила Step-File Architecture (JIT-загрузка одного `step-XX`, обязательные CHECKPOINT 1 / CHECKPOINT 2 через `ctx agent checkpoint create` + `ctx agent page wait` + `ctx agent page close`, двухзонная модель контракта, Blind Hunter + Edge Case Hunter) сохраняются полностью, но излагаются чище и компактнее.

## Verification

- `go test -race ./internal/ctxclient/... ./internal/harness/...` (проверка встроенных скиллов и `engine_guidance.go`)
- `ctx agent spec validate --dir . --change improve-ctx-skills`
- Проверка отсутствия устаревших ссылок (`./cmd/harness-hook`, `go run ./cmd/ctx spec archive`) в `.agents/skills/`.

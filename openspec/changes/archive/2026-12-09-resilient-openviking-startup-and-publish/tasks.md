# Tasks: resilient-openviking-startup-and-publish

- [x] 1. Добавить health-gate (`healthFn` перед `publishFn`) в `publishBuiltinOpenVikingSkillsWithRetry` в `cmd/ctx-serve/main.go`.
- [x] 2. Проверить и обновить `depends_on` (`openviking: condition: service_healthy`) в `deploy/docker/docker-compose.yml`.
- [x] 3. Добавить модульный тест `TestPublishBuiltinOpenVikingSkillsWaitsForHealth` в `cmd/ctx-serve/skills_startup_test.go` и прогнать `ctx agent check --dir <wt>` и `ctx agent arch check --dir <wt>`.

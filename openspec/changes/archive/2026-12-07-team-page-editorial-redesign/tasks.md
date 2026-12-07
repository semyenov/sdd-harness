# Tasks: team-page-editorial-redesign

- [x] 1.1 Удалить scaffold-каталог `openspec/changes/team-page-editorial-redesign/specs/team-page-editorial-redesign/` и дополнить view-модель в `internal/api/team_page.go` (`Initials`, `RoleLabel`, `CreatedDate`, `IsLastActiveAdmin`, `OpenCreateForm`).
- [x] 1.2 Переписать `internal/api/templates/team.html` и добавить выделенные редакционные стили `.tg-team-*` (включая мобильную адаптацию и поповер меню действий без обрезания) в `internal/api/templates/styles.css`.
- [x] 1.3 Обновить и прогнать автотесты в `internal/api/actor_access_lifecycle_test.go`, выполнить `go vet ./...`, `go test -race ./internal/api -run "TestActor|TestTeamPage"` и `ctx agent spec validate`.

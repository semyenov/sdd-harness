# Tasks: harness-main-presence-leases

- [x] 1. Добавить `PeerPresence`, `peerPresence` и `peerPendingNotices` в `internal/harness/engine.go` (обновление на хуках, TTL-очистка, дренаж на `BeforeTurn`).
- [x] 2. Обновить `Daemon.syncLeasesOnce` и `checkWorktreeLeaseConflictLocked` в `internal/harness/leases.go` для публикации presence-leases `<repo>/<branch>@<agent>` на `main` без взаимных блокировок.
- [x] 3. Расширить `DeliverPeerConsultNotice` в `internal/harness/engine_sessions.go` на маршрутизацию и `WakeTarget` для сессий в `peerPresence`.
- [x] 4. Добавить тесты в `internal/harness/main_presence_lease_test.go`, прогнать `go vet ./...`, `go test -race ./internal/harness/...` и `ctx agent spec validate`.

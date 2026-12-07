# Tasks: ctx-auth-doctor-and-web-first

- [x] 1. Реализовать безопасное хранилище профилей `internal/ctxclient/credentials.go` (`0700`/`0600`, атомарная запись, нормализация origin URL, валидация имени профиля)
- [x] 2. Добавить `ResolveTokenWithSource` в `internal/ctxclient/token.go` с приоритетом `flag > env > profile (matching origin) > loopback .env` и сохранить совместимость `ResolveLocalToken`
- [x] 3. Реализовать `internal/ctxclient/doctor.go` (`RunDoctor`: `/health`, `/api/v1/me` + источник токена, сокет `harnessd`, свежесть бинарников vs последний коммит `git log -1`, хуки worktree, `AuditSpool`)
- [x] 4. Добавить unit-тесты `internal/ctxclient/auth_doctor_test.go`
- [x] 5. Реализовать CLI-команды `ctx auth login|whoami|switch|logout`, `ctx doctor` и `ctx open` в `cmd/ctx/auth_doctor.go` и зарегистрировать их в `cmd/ctx/main.go`
- [x] 6. Добавить CLI-тесты `cmd/ctx/auth_doctor_test.go` (включая проверку отсутствия утечки сырых токенов)
- [x] 7. Пройти `ctx agent check`, `go build ./...`, `ctx agent spec validate`, аудит `cmd/harness-hook` (stdlib-only) и двойное ревью (Blind Hunter + Edge Case Hunter)

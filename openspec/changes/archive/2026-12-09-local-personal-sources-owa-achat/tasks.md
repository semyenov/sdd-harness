# Tasks: local-personal-sources-owa-achat

- [x] 1. Обновить `openspec/architecture.yaml` (добавить `sources`/`security` в `cmd-ctx.allowed_imports` и `exchange-owa`/`achat-express` в `c1.external_systems`).
- [x] 2. Реализовать `internal/sources/localstore/` (помесячный `0600` JSONL-архив, дедупликация/редакции, очистка секретов/PII, `Search`, `GetByID`) и unit-тесты.
- [x] 3. Реализовать `internal/sources/owa/` (read-only OWA JSON клиент через `curl --ntlm -K -` и macOS Keychain, без утечки кредов в argv) и unit-тесты.
- [x] 4. Реализовать `internal/sources/achat/` (чистый Go HTTP + RFC 6455 WebSocket CDP-клиент для А-Чата с пропуском непрочитанных по умолчанию) и unit-тесты.
- [x] 5. Добавить CLI `ctx source sync|search|show|attach` в `cmd/ctx/source_cmd.go` и `cmd/ctx/main.go`, покрыть тестами в `cmd/ctx/source_cmd_test.go`, пройти `go test`, `go vet`, `ctx agent arch check`.

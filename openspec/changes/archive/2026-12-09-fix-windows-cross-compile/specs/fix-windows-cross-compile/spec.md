# Spec Delta: fix-windows-cross-compile

## ADDED Requirements

### Requirement: Кросс-компиляция клиентского CLI под Windows (`GOOS=windows`)
The client binary `./cmd/ctx` (including `internal/harness` and `internal/ctxclient`) MUST compile cleanly with `CGO_ENABLED=0 GOOS=windows GOARCH=amd64` while preserving `syscall.O_NOFOLLOW | syscall.O_NONBLOCK` and `renameio.WriteFile` on Unix platforms (`!windows`).

#### Scenario: Сборка ./cmd/ctx под GOOS=windows GOARCH=amd64 завершается без ошибок
- GIVEN разработчик запускает `CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./cmd/ctx`
- WHEN Go компилирует пакеты `internal/harness` и `internal/ctxclient`
- THEN сборка завершается с кодом 0 без ошибок `undefined: syscall.O_NOFOLLOW` и `undefined: renameio.WriteFile`

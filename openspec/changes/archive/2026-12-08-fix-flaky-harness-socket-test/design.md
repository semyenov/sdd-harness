# Design: Стабилизация `TestBuildAgentCommandRestartsStaleHarnessSocket`

## Architecture

- `TestHelperHarnessSocketListener` в `internal/ctxclient/ctxclient_test.go` слушает Unix-сокет до 15s (или пока существует каталог сокета, проверяя каждые 100ms, чтобы при `t.Cleanup` / `os.RemoveAll(sockDir)` процесс завершался за <=100ms, не оставляя висящих фоновых процессов!).
- В `internal/ctxclient/chat.go` проверяем окно ожидания готовности сокета (если оно <5s, увеличиваем до 5s с шагом 50ms).

## Code Map

- `internal/ctxclient/ctxclient_test.go` — детерминированный `TestHelperHarnessSocketListener`.
- `internal/ctxclient/chat.go` — таймаут ожидания автостарта `harnessd` (при необходимости).

## Spec Change Log
<!-- Append-only -->

## Review Triage Log
<!-- Append-only -->

## Verification Strategy

- `go test -race -count=5 -run TestBuildAgentCommandRestartsStaleHarnessSocket ./internal/ctxclient/...`
- `go test -count=1 ./internal/ctxclient/...`
- `ctx agent spec validate --dir <wt> --change fix-flaky-harness-socket-test`

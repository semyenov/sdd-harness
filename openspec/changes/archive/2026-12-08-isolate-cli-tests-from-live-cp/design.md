# Design: Изоляция тестов `cmd/ctx` и `internal/ctxclient` от живого `control-plane`

## Architecture

- `cmd/ctx/testmain_test.go` и `internal/ctxclient/testmain_test.go` реализуют `TestMain(m *testing.M)`:
  - Создают изолированный `os.MkdirTemp("", "sdd-test-home-*")` и устанавливают `HOME`, `XDG_CONFIG_HOME`.
  - Устанавливают `SDD_CONTROL_PLANE_URL=http://127.0.0.1:1` и очищают `SDD_CONFIG_PATH`, `SDD_AUTH_TOKEN`, `SDD_TOKEN`, `SDD_API_KEY`, `SDD_ACTOR_ID`.
  - Удаляют временный каталог по завершении `m.Run()`.
- Тесты, которым нужен собственный mock `control-plane`, продолжают задавать `t.Setenv("SDD_CONTROL_PLANE_URL", srv.URL)` или передавать `--url` — они полностью совместимы с `TestMain`.

## Code Map

- `cmd/ctx/testmain_test.go` — `TestMain` + `TestEnvironmentIsolatedFromLiveControlPlane`.
- `internal/ctxclient/testmain_test.go` — `TestMain` + `TestEnvironmentIsolatedFromLiveControlPlane`.

## Spec Change Log
<!-- Append-only -->

## Review Triage Log
<!-- Append-only -->

## Verification Strategy

- `go test -count=1 ./cmd/ctx/... ./internal/ctxclient/...`
- Проверка, что при прогоне `go test` в живом `control-plane` (`127.0.0.1:8799`) не появляется ни одной новой задачи.
- `ctx agent spec validate --dir <wt> --change isolate-cli-tests-from-live-cp`

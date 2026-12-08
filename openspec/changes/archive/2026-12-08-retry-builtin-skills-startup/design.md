# Design: Фоновый retry `PublishBuiltinSkills` на старте `control-plane`

## Architecture

- `publishBuiltinSkillsWithRetry` использует `backoff.Retry` из `github.com/cenkalti/backoff/v5` (`InitialInterval: 2s`, `MaxInterval: 15s`, `MaxTries: 5`, `attemptTimeout: 15s`).
- На `main()` запускается в фоновой горутине, передающей `ctx` от `signal.NotifyContext`, поэтому graceful shutdown немедленно отменяет ожидание между попытками.

## Code Map

- `cmd/control-plane/main.go` — `publishBuiltinSkillsWithRetry` и вызов из `main()`.
- `cmd/control-plane/main_test.go` — unit-тесты ретраев и отмены контекста.

## Spec Change Log
<!-- Append-only -->

## Review Triage Log
<!-- Append-only -->

## Verification Strategy

- `go build ./...`, `go vet ./...`, `go test -race -count=1 ./cmd/control-plane/...`
- `ctx agent spec validate --dir <wt> --change retry-builtin-skills-startup`

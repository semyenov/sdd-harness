# Design: Эксклюзивный single-instance `flock` в `harness.Daemon.Start`

## Architecture

1. `internal/harness/daemon_lock_unix.go` (`//go:build unix`):
   - `var ErrDaemonAlreadyRunning = errors.New("ctx daemon already running")`
   - `acquireDaemonSocketLock(sockPath string) (func(), error)`:
     - Открывает `sockPath + ".lock"` с флагами `os.O_CREATE|os.O_RDWR` и правами `0o600`.
     - Вызывает `syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)`.
     - При `syscall.EWOULDBLOCK` / `syscall.EAGAIN` закрывает файл и возвращает `fmt.Errorf("%w on %s", ErrDaemonAlreadyRunning, sockPath)`.
     - При успехе записывает текущий PID (информативно) и возвращает `unlock`, который выполняет `syscall.Flock(..., LOCK_UN)` и `f.Close()`.
2. `internal/harness/daemon_lock_other.go` (`//go:build !unix`):
   - `acquireDaemonSocketLock` возвращает no-op `unlock, nil`.
3. `internal/harness/daemon.go`:
   - В `Start(ctx)` сразу после `os.MkdirAll(sockDir, dirPerm)` и **до** `os.Remove(d.cfg.SocketPath)`:
     ```go
     unlock, err := acquireDaemonSocketLock(d.cfg.SocketPath)
     if err != nil {
         return err
     }
     defer unlock()
     ```

## Code Map

- `internal/harness/daemon_lock_unix.go` — `ErrDaemonAlreadyRunning` и `acquireDaemonSocketLock` поверх `syscall.Flock`.
- `internal/harness/daemon_lock_other.go` — non-Unix заглушка.
- `internal/harness/daemon.go` — вызов `acquireDaemonSocketLock` в `Daemon.Start` до `os.Remove`.
- `internal/harness/daemon_lock_test.go` — тесты на блокировку второго экземпляра, сохранность живого сокета и повторный старт после остановки первого.

## Verification Strategy

- `go test -race ./internal/harness/...`
- `ctx agent spec validate --dir <wt> --change daemon-single-instance-flock`
- `ctx agent arch check --dir <wt>`

## Spec Change Log

## Review Triage Log

- 2026-12-11: self-review (`daemon.go`, `daemon_lock_unix.go`, `daemon_lock_other.go`, `daemon_lock_test.go`, `go test -race -run TestDaemonSingleInstanceFlock ./internal/harness/...` PASS): `intent_gap=0, bad_spec=0, patch=0, defer=0, reject=0`, `addressed_findings=none`.

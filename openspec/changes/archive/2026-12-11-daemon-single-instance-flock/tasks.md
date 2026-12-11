# Tasks: daemon-single-instance-flock

- [x] 1. Добавить `internal/harness/daemon_lock_unix.go` и `internal/harness/daemon_lock_other.go` с `ErrDaemonAlreadyRunning` и неблокирующим `flock` на `<SocketPath>.lock`.
- [x] 2. Подключить `acquireDaemonSocketLock` в `internal/harness/daemon.go` (`Daemon.Start`) строго до `os.Remove(d.cfg.SocketPath)` с `defer unlock()`.
- [x] 3. Добавить тесты в `internal/harness/daemon_lock_test.go` на отказ второго `Daemon.Start` с `ErrDaemonAlreadyRunning`, сохранность рабочего сокета первого демона и успешный рестарт после остановки первого.
- [x] 4. Прогнать `go test -race ./internal/harness/...`, `ctx agent spec validate` и `ctx agent arch check`.

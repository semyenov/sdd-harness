---
owned_paths:
  - internal/harness/daemon.go
  - internal/harness/daemon_lock_unix.go
  - internal/harness/daemon_lock_other.go
  - internal/harness/daemon_lock_test.go
---

# Proposal: Эксклюзивный single-instance `flock` в `harness.Daemon.Start`

## Why

В `internal/harness/daemon.go` метод `Daemon.Start` безусловно удаляет `d.cfg.SocketPath` (`os.Remove`) и создает новый Unix-сокет без межпроцессной блокировки. При таймауте хука `tryAutoStartDaemonForHook` спавнит новый процесс `ctx daemon run`, который перезаписывает сокет поверх живого демона. Предыдущий демон не завершается и продолжает крутить фоновые горутины `auditLoop`, `sseLoop` и `leaseLoop`. На практике это приводит к накоплению десятков зомби-демонов (23+ процессов), шторму запросов на `ctx-serve`, `ctx-postgres` и `ctx-openviking`, и резкому замедлению Web UI.

## What Changes

- Добавить экспортную ошибку `ErrDaemonAlreadyRunning` и межпроцессный неблокирующий `flock` на `<SocketPath>.lock` (`0o600`) в `internal/harness/daemon_lock_unix.go` (с no-op заглушкой для non-Unix в `daemon_lock_other.go`).
- В `Daemon.Start` захватывать эксклюзивный `flock` **до** `os.Remove(d.cfg.SocketPath)` и запуска фоновых горутин (`auditLoop`/`sseLoop`/`leaseLoop`), освобождая его при выходе из `Start`.
- Если lock уже занят другим живым экземпляром, `Daemon.Start` немедленно возвращает ошибку, обернутую вокруг `ErrDaemonAlreadyRunning`, не удаляя существующий сокет.
- Добавить автоматические тесты в `internal/harness/daemon_lock_test.go`, проверяющие конкурентный запуск двух `Daemon.Start` на один сокет и повторный запуск после штатной остановки первого демона.

## Boundaries & Constraints

- **Always:**
  - Захватывать `flock` строго до `os.Remove(d.cfg.SocketPath)`.
  - Использовать только Go stdlib (`syscall.Flock` / `os.OpenFile` с `0o600`), без внешних зависимостей.
  - Держать тесты герметичными (`t.TempDir()`, без обращения к хостовому `~/.ctx`).
- **Ask First:**
  - Изменение поведения `cmd/ctx/hook_cmd.go` или `LaunchAgent`.
- **Never:**
  - Не удалять `.lock`-файл до снятия `flock` (чтобы избежать race condition с новым inode).

## Non-Goals

- Изменение River-воркеров `ctx-serve` или конфигурации `ctx-openviking`.

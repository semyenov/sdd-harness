//go:build unix

package harness

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

// ErrDaemonAlreadyRunning возвращается при попытке запустить второй экземпляр ctx daemon
// на уже занятом Unix-сокете.
var ErrDaemonAlreadyRunning = errors.New("ctx daemon already running")

// acquireDaemonSocketLock захватывает эксклюзивный неблокирующий flock на <sockPath>.lock.
// Блокировка удерживается до вызова возвращенной функции unlock (или завершения процесса).
func acquireDaemonSocketLock(sockPath string) (func(), error) {
	lockPath := sockPath + ".lock"
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open daemon lock %s: %w", lockPath, err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, fmt.Errorf("%w on %s", ErrDaemonAlreadyRunning, sockPath)
		}
		return nil, fmt.Errorf("flock daemon lock %s: %w", lockPath, err)
	}
	_ = f.Truncate(0)
	_, _ = f.Seek(0, 0)
	_, _ = fmt.Fprintf(f, "%d\n", os.Getpid())

	unlock := func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}
	return unlock, nil
}

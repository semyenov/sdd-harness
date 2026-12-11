//go:build !unix

package harness

import "errors"

// ErrDaemonAlreadyRunning возвращается при попытке запустить второй экземпляр ctx daemon
// на уже занятом сокете.
var ErrDaemonAlreadyRunning = errors.New("ctx daemon already running")

func acquireDaemonSocketLock(_ string) (func(), error) {
	return func() {}, nil
}

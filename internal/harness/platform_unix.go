//go:build !windows

package harness

import (
	"os"
	"syscall"
)

func openEvidenceFlags() int {
	return os.O_RDONLY | syscall.O_NOFOLLOW | syscall.O_NONBLOCK
}

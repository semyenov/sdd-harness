//go:build !windows

package harness

import (
	"os"
	"syscall"

	"github.com/google/renameio/v2"
)

func openEvidenceFlags() int {
	return os.O_RDONLY | syscall.O_NOFOLLOW | syscall.O_NONBLOCK
}

func atomicWriteFile(path string, data []byte, perm os.FileMode) error {
	return renameio.WriteFile(path, data, perm)
}

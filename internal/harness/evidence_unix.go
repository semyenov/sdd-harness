//go:build unix

package harness

import (
	"fmt"
	"os"
	"syscall"
)

func openEvidenceFile(absPath string) (*os.File, error) {
	f, err := os.OpenFile(absPath, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("open with O_NOFOLLOW: %w", err)
	}
	return f, nil
}

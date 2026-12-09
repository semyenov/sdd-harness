//go:build windows

package harness

import (
	"fmt"
	"os"
)

func openEvidenceFile(absPath string) (*os.File, error) {
	f, err := os.OpenFile(absPath, os.O_RDONLY, 0)
	if err != nil {
		return nil, fmt.Errorf("open evidence file: %w", err)
	}
	return f, nil
}

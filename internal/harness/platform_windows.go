//go:build windows

package harness

import (
	"os"
)

func openEvidenceFlags() int {
	return os.O_RDONLY
}

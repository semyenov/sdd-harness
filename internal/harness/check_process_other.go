//go:build !darwin && !linux

package harness

import "os/exec"

func configureCheckProcess(_ *exec.Cmd) {}

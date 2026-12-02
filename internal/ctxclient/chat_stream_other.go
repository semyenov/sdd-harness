//go:build windows

package ctxclient

import "os/exec"

func setAgentProcessGroup(cmd *exec.Cmd) {}

func killAgentProcessGroup(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Kill()
}

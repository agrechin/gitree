//go:build unix

package gitstatus

import (
	"os/exec"
	"syscall"
)

// detach starts git in a new session without a controlling terminal, so ssh and credential helpers fail fast
// instead of prompting over the spinner. Git leads the session's process group, so cancellation kills the whole
// group: helpers git spawned (ssh, upload-pack, credential helpers) would otherwise outlive it and hold its pipes.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}

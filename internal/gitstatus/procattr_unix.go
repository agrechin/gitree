//go:build unix

package gitstatus

import "syscall"

// detachedProcAttr starts the child in a new session without a controlling terminal,
// so ssh and credential helpers fail fast instead of prompting over the spinner.
func detachedProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true}
}

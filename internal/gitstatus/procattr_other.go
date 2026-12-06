//go:build !unix

package gitstatus

import "syscall"

// detachedProcAttr is a no-op where sessions are not available.
func detachedProcAttr() *syscall.SysProcAttr {
	return nil
}

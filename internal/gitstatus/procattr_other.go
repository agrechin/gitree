//go:build !unix

package gitstatus

import "os/exec"

// detach keeps the default process handling where sessions and process groups are not available.
func detach(_ *exec.Cmd) {}

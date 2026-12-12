//go:build !windows

package checks

import (
	"context"
	"os/exec"
	"syscall"
)

// shellCommand runs cmd via /bin/sh in its own process group so that a
// timeout kills the plugin and any children it spawned.
func shellCommand(ctx context.Context, cmd string) *exec.Cmd {
	c := exec.CommandContext(ctx, "/bin/sh", "-c", cmd)
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGKILL) }
	return c
}

//go:build windows

package checks

import (
	"context"
	"os/exec"
)

func shellCommand(ctx context.Context, cmd string) *exec.Cmd {
	return exec.CommandContext(ctx, "cmd", "/C", cmd)
}

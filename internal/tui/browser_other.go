//go:build !linux

package tui

import (
	"context"
	"os/exec"
)

func openDefaultBrowser(ctx context.Context, address string) error {
	return exec.CommandContext(ctx, "xdg-open", address).Run()
}

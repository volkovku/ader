package tui

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/unix"
)

func openDefaultBrowser(ctx context.Context, address string) error {
	cmd := exec.CommandContext(ctx, "xdg-open", address)
	// xdg-open waits for the KDE helper as its child. Cancel both launchers
	// before handoff by putting them in a separate process group.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := unix.Kill(-cmd.Process.Pid, unix.SIGKILL)
		if errors.Is(err, unix.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	return cmd.Run()
}

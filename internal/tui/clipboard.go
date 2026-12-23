//go:build !windows

package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"time"
)

func writeSystemClipboard(text string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "linux":
		switch {
		case os.Getenv("WAYLAND_DISPLAY") != "":
			cmd = exec.CommandContext(ctx, "wl-copy", "--type", "text/plain;charset=utf-8")
		case os.Getenv("DISPLAY") != "":
			return writeX11Clipboard(ctx, text)
		default:
			return errors.New("no local clipboard session")
		}
	case "darwin":
		cmd = exec.CommandContext(ctx, "/usr/bin/osascript", "-l", "JavaScript", "-e", macClipboardScript)
	default:
		return errors.New("no system clipboard adapter")
	}
	cmd.Stdin = strings.NewReader(text)
	cmd.WaitDelay = 250 * time.Millisecond
	// Clipboard owners can outlive the command that starts them. Leave stdout
	// and stderr on the null device so an inherited pipe cannot block Wait.
	return cmd.Run()
}

func writeX11Clipboard(ctx context.Context, text string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stdin, input, err := os.Pipe()
	if err != nil {
		return err
	}
	defer stdin.Close()
	defer input.Close()
	deadline, _ := ctx.Deadline()
	if err := input.SetWriteDeadline(deadline); err != nil {
		return err
	}

	// Run xclip as the owner, not a short-lived launcher that may report
	// success when its fork fails. Its session must not receive Ader's HUP.
	owner := exec.Command("xclip", "-selection", "clipboard", "-in", "-target", "UTF8_STRING", "-quiet")
	owner.Stdin = stdin
	owner.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := owner.Start(); err != nil {
		return err
	}
	stdin.Close()
	done := make(chan struct{})
	var ownerErr error
	go func() {
		ownerErr = owner.Wait()
		close(done)
		cancel()
	}()
	confirmed := false
	defer func() {
		if !confirmed {
			_ = owner.Process.Kill()
			<-done
		}
	}()

	if _, err := io.WriteString(input, text); err != nil {
		return err
	}
	input.Close()
	// X11 ownership is asynchronous. Verify the contents of CLIPBOARD, not
	// just process startup; only the readback repeats while the owner starts.
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	for ctx.Err() == nil {
		match := clipboardMatch{remaining: text}
		// A pending request stays with the previous owner even after xclip
		// claims the selection, so one stalled request cannot use the budget.
		probeCtx, cancelProbe := context.WithTimeout(ctx, 500*time.Millisecond)
		probe := exec.CommandContext(probeCtx, owner.Path, "-selection", "clipboard", "-out", "-target", "UTF8_STRING")
		probe.Stdout = &match
		probe.WaitDelay = 250 * time.Millisecond
		err := probe.Run()
		cancelProbe()
		if err == nil && !match.different && match.remaining == "" && ctx.Err() == nil {
			confirmed = true
			return nil
		}
		select {
		case <-ctx.Done():
		case <-tick.C:
		}
	}
	select {
	case <-done:
		if ownerErr != nil {
			return fmt.Errorf("xclip owner: %w", ownerErr)
		}
		return errors.New("xclip owner exited before confirming the selection")
	default:
		return errors.New("X11 clipboard did not return the requested text")
	}
}

type clipboardMatch struct {
	remaining string
	different bool
}

func (m *clipboardMatch) Write(data []byte) (int, error) {
	if !m.different {
		if len(data) > len(m.remaining) || string(data) != m.remaining[:len(data)] {
			m.different = true
		} else {
			m.remaining = m.remaining[len(data):]
		}
	}
	return len(data), nil
}

// pbcopy treats some input signatures as rich text or PostScript. Use the
// native string type explicitly, with the selected UTF-8 bytes only on stdin.
const macClipboardScript = `
ObjC.import('Foundation');
ObjC.import('AppKit');
function run() {
	const bytes = $.NSFileHandle.fileHandleWithStandardInput.readDataToEndOfFile;
	const text = $.NSString.alloc.initWithDataEncoding(bytes, $.NSUTF8StringEncoding);
	if (text.isNil()) {
		throw new Error('Invalid clipboard text');
	}
	const clipboard = $.NSPasteboard.generalPasteboard;
	clipboard.clearContents;
	if (!clipboard.setStringForType(text, $.NSPasteboardTypeString)) {
		throw new Error('Could not write clipboard');
	}
}
`

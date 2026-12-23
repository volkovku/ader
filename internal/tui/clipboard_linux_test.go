package tui

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func clipboardHelper(t *testing.T, name string) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("DISPLAY", ":ader-test")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("ADER_TEST_CLIPBOARD_DIR", dir)
	const script = `#!/bin/sh
set -eu
cd "$ADER_TEST_CLIPBOARD_DIR"
case " $* " in
  *" -out "*)
    if [ -f stall-first ]; then
        /bin/rm stall-first
        exec /bin/sleep 60
    fi
    if [ -f wrong ]; then printf 'some other selection'; else /bin/cat payload; fi
    exit
    ;;
esac
printf '%s\n' "$*" >> calls
if [ -f fail ]; then exit 19; fi
case " $* " in
  *" -quiet "*)
    if [ -f fork-fails ]; then exit 19; fi
    /bin/cat > pending
    if [ -f pid ]; then kill "$(/bin/cat pid)" 2>/dev/null || :; fi
    printf '%s\n' "$$" > pid
    /bin/mv pending payload
    exec /bin/sleep 60
    ;;
esac
if [ -f fork-fails ]; then exit 0; fi
/bin/cat > payload
if [ -f persist ]; then
    /bin/sleep 60 &
    printf '%s\n' "$!" > pid
fi
`
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if data, err := os.ReadFile(filepath.Join(dir, "pid")); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil {
				if p, err := os.FindProcess(pid); err == nil {
					_ = p.Kill()
				}
			}
		}
	})
	return dir
}

func clipboardFixtureFile(t *testing.T, dir, file string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return string(data)
}

func clipboardFixtureFlag(t *testing.T, dir, file string, set bool) {
	t.Helper()
	path := filepath.Join(dir, file)
	var err error
	if set {
		err = os.WriteFile(path, nil, 0o600)
	} else {
		err = os.Remove(path)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func TestSystemClipboardX11RequiresVerifiedReadback(t *testing.T) {
	const payload = "⌘ e\u0301\nnext line\n"
	t.Run("helper background fork can falsely return success", func(t *testing.T) {
		dir := clipboardHelper(t, "xclip")
		clipboardFixtureFlag(t, dir, "fork-fails", true)
		if err := writeSystemClipboard(payload); err == nil {
			t.Fatal("reported success even though the helper could not own the clipboard")
		}
		if got := clipboardFixtureFile(t, dir, "payload"); got != "" {
			t.Fatalf("unexpected payload from failed owner: %q", got)
		}
	})
	t.Run("alive but not serving requested contents", func(t *testing.T) {
		dir := clipboardHelper(t, "xclip")
		clipboardFixtureFlag(t, dir, "wrong", true)
		if err := writeSystemClipboard(payload); err == nil {
			t.Fatal("reported success while clipboard still served different data")
		}
		if pid, err := strconv.Atoi(strings.TrimSpace(clipboardFixtureFile(t, dir, "pid"))); err == nil {
			if _, err := unix.Getsid(pid); !errors.Is(err, unix.ESRCH) {
				t.Fatalf("failed owner %d was not stopped and reaped: %v", pid, err)
			}
		} else {
			t.Fatal("foreground owner did not start")
		}
	})
	t.Run("stalled previous owner", func(t *testing.T) {
		dir := clipboardHelper(t, "xclip")
		clipboardFixtureFlag(t, dir, "stall-first", true)
		if err := writeSystemClipboard(payload); err != nil {
			t.Fatalf("later readback should confirm the clipboard despite the stalled first request: %v", err)
		}
		if got := clipboardFixtureFile(t, dir, "payload"); got != payload {
			t.Fatalf("clipboard = %q, want %q", got, payload)
		}
	})
	t.Run("verified and detached", func(t *testing.T) {
		dir := clipboardHelper(t, "xclip")
		if err := writeSystemClipboard(payload); err != nil {
			t.Fatal(err)
		}
		pid, err := strconv.Atoi(strings.TrimSpace(clipboardFixtureFile(t, dir, "pid")))
		if err != nil {
			t.Fatalf("no live clipboard owner: %v", err)
		}
		if sid, err := unix.Getsid(pid); err != nil || sid != pid {
			t.Fatalf("owner %d has session %d (%v); want its own session", pid, sid, err)
		}
	})
}

func TestSystemClipboardLinux(t *testing.T) {
	const payload = "żółć e\u0301\n界  ☀️\n$(not a command)\n"
	for _, tc := range []struct{ helper, wayland, args string }{
		{"wl-copy", "ader-test-wayland", "--type text/plain;charset=utf-8\n"},
		{"xclip", "", "-selection clipboard -in -target UTF8_STRING -quiet\n"},
	} {
		t.Run(tc.helper, func(t *testing.T) {
			dir := clipboardHelper(t, tc.helper)
			t.Setenv("WAYLAND_DISPLAY", tc.wayland)
			if err := writeSystemClipboard(payload); err != nil {
				t.Fatalf("copy: %v", err)
			}
			if got := clipboardFixtureFile(t, dir, "payload"); got != payload {
				t.Fatalf("payload = %q, want %q", got, payload)
			}
			if got := clipboardFixtureFile(t, dir, "calls"); got != tc.args {
				t.Fatalf("arguments = %q, want %q", got, tc.args)
			}
			clipboardFixtureFlag(t, dir, "fail", true)
			if err := writeSystemClipboard("must not replace clipboard"); err == nil {
				t.Fatal("copy reported success after helper exited with an error")
			}
			if got := clipboardFixtureFile(t, dir, "payload"); got != payload {
				t.Fatalf("failure replaced payload: %q", got)
			}
		})
	}
	t.Run("no session", func(t *testing.T) {
		dir := clipboardHelper(t, "xclip")
		t.Setenv("DISPLAY", "")
		if err := writeSystemClipboard(payload); err == nil || clipboardFixtureFile(t, dir, "calls") != "" {
			t.Fatalf("no-session copy should fail without starting a helper: %v", err)
		}
	})
	t.Run("missing helper", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		t.Setenv("WAYLAND_DISPLAY", "")
		t.Setenv("DISPLAY", ":ader-test")
		if err := writeSystemClipboard(payload); err == nil {
			t.Fatal("copy reported success with no helper")
		}
	})
}

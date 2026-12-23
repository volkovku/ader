//go:build linux

package tui

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestBrowserTranslationCancelsDesktopLauncher(t *testing.T) {
	if os.Getenv(translationRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 80, 24, []string{translationRealGUIEnv + "=1"}, true)
		return
	}
	dir := t.TempDir()
	t.Setenv("ADER_BROWSER_FIXTURE", dir)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	for name, script := range map[string]string{
		"xdg-open": `#!/bin/sh
mode="$(cat "$ADER_BROWSER_FIXTURE/mode")"
printf '%s\n' "$$" > "$ADER_BROWSER_FIXTURE/xdg-pid-$mode"
kde-open "$mode" "$1"
exit $?
`,
		"kde-open": `#!/bin/sh
printf '%s\n' "$$" > "$ADER_BROWSER_FIXTURE/kde-pid-$1"
case "$1" in
before)
  ;;
after)
  setsid "$ADER_BROWSER_FIXTURE/browser" "$2" &
  ;;
error)
  exit 3
  ;;
esac
for attempt in $(seq 1 200); do
  if [ -e "$ADER_BROWSER_FIXTURE/release-helper" ]; then
    printf '%s\n' "$2" > "$ADER_BROWSER_FIXTURE/late-open"
    exit 0
  fi
  sleep .02
done
exit 4
`,
		"browser": `#!/bin/sh
printf '%s\n' "$$" > "$ADER_BROWSER_FIXTURE/browser-pid"
for attempt in $(seq 1 200); do
  if [ -e "$ADER_BROWSER_FIXTURE/release-browser" ]; then
    printf '%s\n' "$1" > "$ADER_BROWSER_FIXTURE/owned-url"
    exit 0
  fi
  sleep .02
done
exit 4
`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	writeFixture := func(name, value string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	readFixture := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(data))
	}
	const address = "https://translate.google.com/?text=a"
	r := newBrowserTranslationReader(t, StartupOptions{
		BrowserTranslationURL: func(context.Context, string) (string, error) { return address, nil },
	}, "abc")
	gui := startChapterModalGUI(t, r)
	wait := func(label string, ready func() bool) { waitRealGUI(t, gui.g, gui.loop, label, ready) }
	waitForLaunch := func(mode string) (xdg, kde int) {
		t.Helper()
		wait("desktop launches its KDE child "+mode, func() bool {
			xdg, _ = strconv.Atoi(readFixture("xdg-pid-" + mode))
			kde, _ = strconv.Atoi(readFixture("kde-pid-" + mode))
			return xdg > 0 && kde > 0
		})
		return xdg, kde
	}

	writeFixture("mode", "before")
	gui.send(t, "v\x1b[1;2CT", "start the desktop handoff")
	xdg, kde := waitForLaunch("before")
	gui.send(t, chapterModalEsc, "cancel before the KDE helper hands off")
	wait("the canceled xdg-open exits", func() bool { return !browserFixtureRunning(xdg) })
	writeFixture("release-helper", "")
	wait("the KDE child either stops or opens the URL", func() bool {
		return !browserFixtureRunning(kde) || readFixture("late-open") != ""
	})
	if got := readFixture("late-open"); got != "" {
		t.Fatalf("the KDE child opened %s after Escape canceled xdg-open", got)
	}
	if err := os.Remove(filepath.Join(dir, "release-helper")); err != nil {
		t.Fatal(err)
	}

	writeFixture("mode", "error")
	gui.send(t, "v\x1b[1;2CT", "start a desktop launcher that returns an error")
	wait("launcher failure is visible", func() bool {
		return strings.Contains(realGUIFrameText(gui.g, "book-status"), "Could not open browser: exit status 3")
	})

	if _, err := exec.LookPath("setsid"); err != nil {
		t.Skip("setsid is needed to simulate the detached browser")
	}
	writeFixture("mode", "after")
	gui.send(t, "T", "retry and let the KDE helper start a detached browser")
	xdg, kde = waitForLaunch("after")
	wait("desktop browser has accepted the URL", func() bool { return readFixture("browser-pid") != "" })
	gui.send(t, chapterModalEsc, "leave selection while the opener is still running")
	wait("both launcher processes exit", func() bool {
		return !browserFixtureRunning(xdg) && !browserFixtureRunning(kde)
	})
	writeFixture("release-browser", "")
	wait("the detached browser completes independently", func() bool {
		return readFixture("owned-url") == address
	})
}

func browserFixtureRunning(pid int) bool {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return false
	}
	stat := string(data)
	state := strings.LastIndex(stat, ") ") + 2
	return state < len(stat) && stat[state] != 'Z'
}

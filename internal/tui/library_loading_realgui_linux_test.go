//go:build linux

package tui

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"ader/internal/library"

	"github.com/jroimartin/gocui"
	"github.com/nsf/termbox-go"
	"golang.org/x/sys/unix"
)

const libraryLoadingRealGUIEnv = "ADER_TUI_LIBRARY_LOADING_REAL_GUI"

func TestLibraryLoadingRealGUIEntryReentry(t *testing.T) {
	if os.Getenv(libraryLoadingRealGUIEnv) == "1" {
		testLibraryLoadingRealGUIEntryReentry(t)
		return
	}
	runLibraryLoadingRealGUITest(t, "TestLibraryLoadingRealGUIEntryReentry", 80, 24)
}

func TestLibraryLoadingRealGUISweepColors(t *testing.T) {
	if os.Getenv(libraryLoadingRealGUIEnv) == "1" {
		testLibraryLoadingRealGUISweepColors(t)
		return
	}
	for _, tc := range []struct {
		name          string
		columns, rows int
	}{
		{name: "normal", columns: 80, rows: 24},
		{name: "minimum", columns: libraryScreenMinWidth, rows: libraryScreenMinHeight},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			runLibraryLoadingRealGUITest(t, "TestLibraryLoadingRealGUISweepColors", tc.columns, tc.rows)
		})
	}
}

func runLibraryLoadingRealGUITest(t *testing.T, testName string, columns, rows int) {
	t.Helper()
	runRealGUITest(t, testName, columns, rows, []string{libraryLoadingRealGUIEnv + "=1"}, false)
}

func runRealGUITest(t *testing.T, testName string, columns, rows int, extraEnv []string, passMaster bool) {
	t.Helper()
	master, slave, err := openTestPTY(columns, rows)
	if err != nil {
		t.Fatalf("open test pty: %v", err)
	}
	defer master.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var output bytes.Buffer
	cmd := exec.CommandContext(ctx, os.Args[0],
		"-test.run=^"+testName+"$", "-test.count=1")
	terminfoDir := t.TempDir()
	env := make([]string, 0, len(os.Environ())+len(extraEnv)+3)
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case "TERM", "TERMINFO", "TERMINFO_DIRS":
			continue
		}
		env = append(env, entry)
	}
	cmd.Env = append(env, extraEnv...)
	cmd.Env = append(cmd.Env, "TERM=xterm-256color", "TERMINFO="+terminfoDir)
	cmd.Stdin = slave
	cmd.Stdout = &output
	cmd.Stderr = &output
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if passMaster {
		cmd.ExtraFiles = []*os.File{master}
	}
	if err := cmd.Start(); err != nil {
		slave.Close()
		t.Fatalf("start real GUI helper: %v", err)
	}
	slave.Close()

	drained := make(chan struct{})
	go func() {
		defer close(drained)
		_, _ = io.Copy(io.Discard, master)
	}()
	waitErr := cmd.Wait()
	<-drained
	if waitErr != nil {
		t.Fatalf("%s real GUI helper failed: %v\n%s", testName, waitErr, output.String())
	}
}

func testLibraryLoadingRealGUIEntryReentry(t *testing.T) {
	configDir, stateDir, homeDir := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", configDir)
	t.Setenv("XDG_STATE_HOME", stateDir)
	t.Setenv("HOME", homeDir)
	t.Setenv("LOCALAPPDATA", filepath.Join(homeDir, "local"))
	t.Setenv("USERPROFILE", homeDir)

	root := t.TempDir()
	const content = `<FictionBook><description><title-info><book-title>Ветер</book-title>
		</title-info></description><body><section><p>Fixture</p></section></body></FictionBook>`
	if err := os.WriteFile(filepath.Join(root, "fixture.fb2"), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	registry, err := library.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.Add(context.Background(), root, "Fixture"); err != nil {
		t.Fatal(err)
	}

	g, err := gocui.NewGui(gocui.Output256)
	if err != nil {
		t.Fatalf("gocui.NewGui: %v", err)
	}
	defer g.Close()

	r := reader{workingDir: root, startDir: root}
	defer func() {
		if r.libraryScreen != nil {
			r.libraryScreen.cancelSearch()
			r.libraryScreen.cancelIndex()
		}
	}()
	if err := r.showBookDialog(g, nil); err != nil {
		t.Fatal(err)
	}
	if !r.opener.active {
		t.Fatal("book dialog did not open for the registered fixture")
	}
	for tab := 0; r.opener.tab != librariesTab && tab < len(r.opener.tabs); tab++ {
		r.opener.switchTab(1)
	}
	if r.opener.tab != librariesTab || len(r.opener.libraries) != 1 ||
		r.opener.libraries[0].Path != root {
		t.Fatalf("libraries tab state: tab=%v tabs=%v libraries=%+v, want fixture %q",
			r.opener.tab, r.opener.tabs, r.opener.libraries, root)
	}

	openAndIndex := func(label string) (*libraryScreen, *libraryLoading) {
		t.Helper()
		if err := r.selectBook(g); err != nil {
			t.Fatalf("%s: selectBook: %v", label, err)
		}
		screen := r.libraryScreen
		if screen == nil {
			t.Fatalf("%s: selectBook did not open the library screen", label)
		}
		loading := screen.loading
		if loading == nil || loading.frame != 0 {
			t.Fatalf("%s: openLibraryScreen loading = %+v, want frame 0 started before any query",
				label, loading)
		}
		if screen.query != "" || screen.mode != librarySearchAll || screen.pending ||
			screen.indexErr != nil || !reflect.DeepEqual(screen.results, librarySearchResult{}) {
			t.Fatalf("%s: opened screen state query=%q mode=%v pending=%t indexErr=%v results=%+v",
				label, screen.query, screen.mode, screen.pending, screen.indexErr, screen.results)
		}
		results, err := g.View(libraryResultsView)
		if err != nil {
			t.Fatalf("%s: results view: %v", label, err)
		}
		if text := strings.Join(results.BufferLines(), "\n"); !strings.Contains(text, "| Loading") {
			t.Fatalf("%s: results pane = %q, want initial Loading line", label, text)
		}
		directory, ok := screen.source.(*library.Directory)
		if !ok {
			t.Fatalf("%s: source %T, want *library.Directory", label, screen.source)
		}
		deadline := time.Now().Add(5 * time.Second)
		for {
			status := directory.Status()
			if status.Indexed {
				if status.BookCount != 1 {
					t.Fatalf("%s: indexed BookCount = %d, want 1", label, status.BookCount)
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: automatic indexing did not finish; status=%+v loading=%+v",
					label, status, screen.loading)
			}
			time.Sleep(2 * time.Millisecond)
		}
		if screen.query != "" || screen.pending || screen.results.err != nil {
			t.Fatalf("%s: indexing changed query/search state: query=%q pending=%t err=%v",
				label, screen.query, screen.pending, screen.results.err)
		}
		return screen, loading
	}

	first, firstLoading := openAndIndex("first open")
	if err := r.escapeLibraryScreen(g); err != nil {
		t.Fatal(err)
	}
	if r.libraryScreen != nil || first.loading != nil || firstLoading.cancel != nil ||
		first.pending || first.timer != nil {
		t.Fatalf("Esc left first screen state: screen=%+v loading=%+v frame=%d cancel=%v pending=%t timer=%v",
			r.libraryScreen, first.loading, firstLoading.frame, firstLoading.cancel, first.pending, first.timer)
	}
	if !r.opener.active || r.opener.tab != librariesTab {
		t.Fatalf("Esc lost registry tab state: active=%t tab=%v", r.opener.active, r.opener.tab)
	}

	second, secondLoading := openAndIndex("reopen")
	if second == first || secondLoading == firstLoading {
		t.Fatal("reopen reused the previous screen or loading state")
	}
	if first.loading != nil || firstLoading.frame != 0 {
		t.Fatalf("reopen changed old screen state: loading=%+v frame=%d", first.loading, firstLoading.frame)
	}
	if err := r.escapeLibraryScreen(g); err != nil {
		t.Fatal(err)
	}
}

func testLibraryLoadingRealGUISweepColors(t *testing.T) {
	configDir, stateDir, homeDir := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", configDir)
	t.Setenv("XDG_STATE_HOME", stateDir)
	t.Setenv("HOME", homeDir)
	t.Setenv("LOCALAPPDATA", filepath.Join(homeDir, "local"))
	t.Setenv("USERPROFILE", homeDir)

	r := reader{
		workingDir: homeDir,
		startDir:   homeDir,
		themeIndex: themeIndexForID(defaultThemeID),
	}
	theme := r.activeTheme()
	if theme.FocusColor == theme.FooterText || theme.FocusColor == theme.FooterBackground ||
		theme.FooterText == theme.FooterBackground {
		t.Fatalf("theme colors are not distinct: focus=%d footer fg=%d bg=%d",
			theme.FocusColor, theme.FooterText, theme.FooterBackground)
	}

	log := &libraryScreenCallLog{}
	screen := &libraryScreen{source: libraryLoadingSource(log, nil)}
	enqueue, enqueued := libraryLoadingCallbacks(32)
	driver := startProgressDriver(t, screen, enqueue)
	phases := []struct {
		name     string
		progress library.IndexProgress
	}{
		{name: "reading", progress: library.IndexProgress{Stage: library.IndexReadingINPX, Percent: 42}},
		{name: "indexing", progress: library.IndexProgress{Stage: library.IndexBuilding, Percent: 100}},
	}
	driver.send(t, phases[0].progress)
	r.libraryScreen = screen
	t.Cleanup(func() {
		screen.cancelSearch()
		screen.cancelIndex()
	})

	g, err := gocui.NewGui(gocui.Output256)
	if err != nil {
		t.Fatalf("gocui.NewGui: %v", err)
	}
	defer g.Close()

	terminalWidth, terminalHeight := g.Size()
	_, _, screenWidth, screenHeight, ok := libraryScreenRect(terminalWidth, terminalHeight)
	if !ok {
		t.Fatalf("terminal %dx%d is below the library screen minimum", terminalWidth, terminalHeight)
	}
	wantColumns, wantRows := screenWidth-2, screenHeight-5
	if wantColumns < 10 {
		t.Fatalf("results interior columns = %d, want supported width of at least 10", wantColumns)
	}

	stop := errors.New("sweep sampled")
	var previousFocus []int
	var sweep uint64
	var step, phase int
	pendingSample := true
	sample := func(*gocui.Gui) error {
		if screen.loading == nil {
			t.Fatal("screen has no active loading state")
		}
		if screen.loading.sweep != sweep {
			t.Fatalf("loading sweep = %d, want %d", screen.loading.sweep, sweep)
		}
		width, height := termbox.Size()
		if width <= 0 || height <= 0 {
			t.Fatalf("termbox size = %dx%d, want positive", width, height)
		}
		buffer := termbox.CellBuffer()
		if len(buffer) < width*height {
			t.Fatalf("termbox cell buffer length = %d, want at least %d", len(buffer), width*height)
		}
		cells := append([]termbox.Cell(nil), buffer[:width*height]...)
		x0, y0, x1, y1, err := g.ViewPosition(libraryResultsView)
		if err != nil {
			t.Fatalf("results view position: %v", err)
		}
		columns, rows := x1-x0-1, y1-y0-1
		if columns != wantColumns || rows != wantRows {
			t.Fatalf("results interior = %dx%d, want %dx%d for terminal %dx%d",
				columns, rows, wantColumns, wantRows, terminalWidth, terminalHeight)
		}
		current := phases[phase]
		label := wantLibraryLoadingLabel(columns, current.progress)
		frames := []rune(libraryLoadingFrames)
		glyph := frames[screen.loading.frame%len(frames)]
		focus := assertRenderedLibraryLoadingColors(t, cells, width, x0+1, y0+1,
			columns, rows, theme, glyph, label, screen.loading.sweep,
			current.name+" tick "+strconv.Itoa(step))
		if previousFocus != nil && reflect.DeepEqual(focus, previousFocus) {
			t.Errorf("%s tick %d accent cells %v did not move from previous %v",
				current.name, step, focus, previousFocus)
		}
		previousFocus = focus
		step++
		if step == len(libraryLoadingFrames) {
			step = 0
			phase++
			previousFocus = nil
			if phase == len(phases) {
				return stop
			}
			driver.send(t, phases[phase].progress)
			pendingSample = true
			return nil
		}
		tick := receiveLibraryScreenEvent(t, enqueued)
		if tick == nil {
			t.Fatal("missing loading tick")
		}
		tick()
		sweep++
		pendingSample = true
		return nil
	}
	g.SetManagerFunc(func(g *gocui.Gui) error {
		if err := r.layout(g); err != nil {
			return err
		}
		if pendingSample {
			pendingSample = false
			g.Update(sample)
		}
		return nil
	})
	if err := g.MainLoop(); !errors.Is(err, stop) {
		t.Fatalf("sweep real GUI loop: %v, want stop sentinel", err)
	}
}

func assertRenderedLibraryLoadingColors(
	t *testing.T,
	cells []termbox.Cell,
	width, originX, originY, columns, rows int,
	theme Theme,
	glyph rune,
	label string,
	sweep uint64,
	sample string,
) []int {
	t.Helper()
	labelRunes := []rune(label)
	labelCells := len(labelRunes)
	lineCells := 2 + labelCells
	column := max(0, (columns-lineCells)/2)
	row := max(0, (rows-1)/2)
	start := int(sweep%uint64(labelCells+1)) - 1
	var focus []int
	for y := 0; y < rows; y++ {
		for x := 0; x < columns; x++ {
			cell := cells[(originY+y)*width+originX+x]
			if cell.Bg != termbox.Attribute(theme.FooterBackground) {
				t.Errorf("%s: cell (%d,%d) background = %d, want footer background %d",
					sample, x, y, cell.Bg, theme.FooterBackground)
			}
			if y == row && x >= column && x < column+lineCells {
				index := x - column
				wantCh := rune(' ')
				wantFg := termbox.Attribute(theme.FooterText)
				switch index {
				case 0:
					wantCh = glyph
				case 1:
				default:
					labelIndex := index - 2
					wantCh = labelRunes[labelIndex]
					if labelIndex >= start && labelIndex < start+2 {
						wantFg = termbox.Attribute(theme.FocusColor)
						focus = append(focus, labelIndex)
					}
				}
				if cell.Ch != wantCh {
					t.Errorf("%s: cell (%d,%d) rune = %q, want %q", sample, x, y, cell.Ch, wantCh)
				}
				if cell.Fg != wantFg {
					t.Errorf("%s: cell (%d,%d) foreground = %d, want %d", sample, x, y, cell.Fg, wantFg)
				}
				continue
			}
			if cell.Ch != ' ' {
				t.Errorf("%s: non-line cell (%d,%d) rune = %q, want space", sample, x, y, cell.Ch)
			}
			if cell.Fg != termbox.Attribute(theme.FooterText) {
				t.Errorf("%s: non-line cell (%d,%d) foreground = %d, want footer foreground %d",
					sample, x, y, cell.Fg, theme.FooterText)
			}
		}
	}
	var wantFocus []int
	for index := 0; index < labelCells; index++ {
		if index >= start && index < start+2 {
			wantFocus = append(wantFocus, index)
		}
	}
	if !reflect.DeepEqual(focus, wantFocus) {
		t.Errorf("%s: accent label cells = %v, want %v", sample, focus, wantFocus)
	}
	return focus
}

func openTestPTY(columns, rows int) (*os.File, *os.File, error) {
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, err
	}
	if err := unix.IoctlSetPointerInt(int(master.Fd()), unix.TIOCSPTLCK, 0); err != nil {
		master.Close()
		return nil, nil, err
	}
	index, err := unix.IoctlGetInt(int(master.Fd()), unix.TIOCGPTN)
	if err != nil {
		master.Close()
		return nil, nil, err
	}
	slave, err := os.OpenFile("/dev/pts/"+strconv.Itoa(index), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		master.Close()
		return nil, nil, err
	}
	if err := unix.IoctlSetWinsize(int(slave.Fd()), unix.TIOCSWINSZ, &unix.Winsize{
		Row: uint16(rows),
		Col: uint16(columns),
	}); err != nil {
		slave.Close()
		master.Close()
		return nil, nil, err
	}
	return master, slave, nil
}

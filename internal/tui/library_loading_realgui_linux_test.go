//go:build linux

package tui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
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
	runRealGUITest(t, "TestLibraryLoadingRealGUIEntryReentry", 80, 24,
		[]string{libraryLoadingRealGUIEnv + "=1"}, true)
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
		{name: "minimum", columns: LibraryScreenMinWidth, rows: LibraryScreenMinHeight},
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

func runRealGUITest(t *testing.T, testName string, columns, rows int, extraEnv []string, passMaster bool, capture ...*bytes.Buffer) {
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

	var sink io.Writer = io.Discard
	if len(capture) > 0 && capture[0] != nil {
		sink = capture[0]
	}
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		_, _ = io.Copy(sink, master)
	}()
	waitErr := cmd.Wait()
	<-drained
	if waitErr != nil {
		t.Fatalf("%s real GUI helper failed: %v\n%s", testName, waitErr, output.String())
	}
}

type libraryRenderedPane struct {
	ok               bool
	width            int
	originX, originY int
	columns, rows    int
	cells            []termbox.Cell
}

func sampleLibraryRenderedPane(g *gocui.Gui) libraryRenderedPane {
	width, height := termbox.Size()
	if width <= 0 || height <= 0 {
		return libraryRenderedPane{}
	}
	x0, y0, x1, y1, err := g.ViewPosition(LibraryResultsView)
	if err != nil {
		return libraryRenderedPane{}
	}
	columns, rows := x1-x0-1, y1-y0-1
	originX, originY := x0+1, y0+1
	if columns <= 0 || rows <= 0 || originX < 0 || originY < 0 ||
		originX+columns > width || originY+rows > height {
		return libraryRenderedPane{}
	}
	buffer := termbox.CellBuffer()
	if len(buffer) < width*height {
		return libraryRenderedPane{}
	}
	return libraryRenderedPane{
		ok:      true,
		width:   width,
		originX: originX,
		originY: originY,
		columns: columns,
		rows:    rows,
		cells:   append([]termbox.Cell(nil), buffer[:width*height]...),
	}
}

func libraryRenderedPaneLines(pane libraryRenderedPane) []string {
	if !pane.ok {
		return nil
	}
	lines := make([]string, pane.rows)
	for row := 0; row < pane.rows; row++ {
		var line strings.Builder
		for column := 0; column < pane.columns; column++ {
			cell := pane.cells[(pane.originY+row)*pane.width+pane.originX+column]
			ch := cell.Ch
			if ch == 0 {
				ch = ' '
			}
			line.WriteRune(ch)
		}
		lines[row] = line.String()
	}
	return lines
}

type libraryGuideViewSnapshot struct {
	viewPresent bool
	columns     int
	rows        int
	lines       []string
	pane        libraryRenderedPane
	currentView string
	cursor      bool
	inputCursor [2]int
	query       string
}

func snapshotLibraryGuideView(g *gocui.Gui, r *AppPresenter) libraryGuideViewSnapshot {
	snap := libraryGuideViewSnapshot{pane: sampleLibraryRenderedPane(g)}
	if snap.pane.ok {
		snap.viewPresent = true
		snap.columns, snap.rows = snap.pane.columns, snap.pane.rows
		snap.lines = libraryRenderedPaneLines(snap.pane)
	}
	if current := g.CurrentView(); current != nil {
		snap.currentView = current.Name()
	}
	snap.cursor = g.Cursor
	if input, err := g.View(LibrarySearchPane); err == nil {
		x, y := input.Cursor()
		snap.inputCursor = [2]int{x, y}
	}
	if r.libraryScreen != nil {
		snap.query = r.libraryScreen.Query
	}
	return snap
}

func assertRenderedLibraryNoResults(t *testing.T, label string, pane libraryRenderedPane) []string {
	t.Helper()
	if !pane.ok {
		t.Fatalf("%s: painted results pane unavailable", label)
	}
	lines := libraryRenderedPaneLines(pane)
	text := strings.Join(lines, "\n")
	if !strings.Contains(text, "No results") {
		t.Errorf("%s: painted results pane = %q, want No results", label, text)
	}
	for _, absent := range []string{"1 book in this library", libraryGuidePromptFull, libraryGuidePromptCompact} {
		if strings.Contains(text, absent) {
			t.Errorf("%s: painted results pane = %q, must not contain guide text %q", label, text, absent)
		}
	}
	return lines
}

func assertRenderedLibraryGuideCells(t *testing.T, label string, pane libraryRenderedPane, theme Theme, bookCount int) []string {
	t.Helper()
	if !pane.ok {
		t.Fatalf("%s: painted results pane unavailable", label)
	}
	lines := libraryRenderedPaneLines(pane)
	assertLibraryGuideRows(t, label, lines, pane.columns, pane.rows, bookCount)
	wantLines := expectedLibraryGuideRows(pane.columns, pane.rows, bookCount)
	for row := 0; row < pane.rows; row++ {
		want := []rune(wantLines[row])
		for column := 0; column < pane.columns; column++ {
			cell := pane.cells[(pane.originY+row)*pane.width+pane.originX+column]
			wantCh := rune(' ')
			if column < len(want) {
				wantCh = want[column]
			}
			if cell.Ch != wantCh {
				t.Errorf("%s: painted cell (%d,%d) rune = %q, want %q",
					label, row, column, cell.Ch, wantCh)
			}
			if cell.Fg != termbox.Attribute(theme.FooterText) {
				t.Errorf("%s: painted cell (%d,%d) foreground = %d, want footer foreground %d",
					label, row, column, cell.Fg, theme.FooterText)
			}
			if cell.Bg != termbox.Attribute(theme.FooterBackground) {
				t.Errorf("%s: painted cell (%d,%d) background = %d, want footer background %d",
					label, row, column, cell.Bg, theme.FooterBackground)
			}
		}
	}
	return lines
}

type libraryEntryIndexGate struct {
	context.Context
	calls       int
	ready       chan struct{}
	release     chan struct{}
	releaseOnce sync.Once
}

func newLibraryEntryIndexGate() *libraryEntryIndexGate {
	return &libraryEntryIndexGate{
		Context: context.Background(),
		ready:   make(chan struct{}),
		release: make(chan struct{}),
	}
}

func (gate *libraryEntryIndexGate) Err() error {
	gate.calls++
	if gate.calls == 1 {
		return nil
	}
	if gate.calls == 2 {
		close(gate.ready)
	}
	<-gate.release
	return context.Canceled
}

func (gate *libraryEntryIndexGate) releaseNow() {
	gate.releaseOnce.Do(func() { close(gate.release) })
}

func blockLibraryDirectoryIndex(t *testing.T, r *AppPresenter, root string) (*libraryEntryIndexGate, <-chan error) {
	t.Helper()
	directory, err := library.NewDirectory(root)
	if err != nil {
		t.Fatalf("open temporary library directory: %v", err)
	}
	if r.libraryDirectories == nil {
		r.libraryDirectories = make(map[string]*library.Directory)
	}
	r.libraryDirectories[root] = directory
	gate := newLibraryEntryIndexGate()
	done := make(chan error, 1)
	go func() {
		done <- directory.PrepareWithProgress(gate, nil)
	}()
	select {
	case <-gate.ready:
	case <-time.After(5 * time.Second):
		gate.releaseNow()
		t.Fatal("timed out holding temporary directory scan before painting loading")
	}
	return gate, done
}

func testLibraryLoadingRealGUIEntryReentry(t *testing.T) {
	configDir, stateDir, homeDir := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", configDir)
	t.Setenv("XDG_STATE_HOME", stateDir)
	t.Setenv("HOME", homeDir)
	t.Setenv("LOCALAPPDATA", filepath.Join(homeDir, "local"))
	t.Setenv("USERPROFILE", homeDir)

	master := os.NewFile(3, "pty-master")
	if master == nil {
		t.Fatal("missing PTY master descriptor")
	}
	defer master.Close()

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
	r := AppPresenter{workingDir: root, startDir: root}
	theme := r.activeTheme()
	var loop *realGUILoop
	var gates []*libraryEntryIndexGate
	defer func() {
		if loop != nil {
			stopErr := loop.stop(g)
			if stopErr != nil && !errors.Is(stopErr, gocui.ErrQuit) {
				t.Errorf("stop MainLoop: %v", stopErr)
			}
			select {
			case <-loop.done:
			default:
				return
			}
		}
		if r.libraryScreen != nil {
			r.libraryScreen.CancelSearch()
			r.libraryScreen.CancelIndex()
		}
		for _, gate := range gates {
			gate.releaseNow()
		}
		g.Close()
	}()
	if err := terminalForTest(&r).bindKeys(g); err != nil {
		t.Fatalf("bindKeys: %v", err)
	}
	if err := terminalForTest(&r).showBookDialog(g, nil); err != nil {
		t.Fatal(err)
	}
	if !r.opener.Active {
		t.Fatal("book dialog did not open for the registered fixture")
	}
	for tab := 0; r.opener.Tab != LibrariesTab && tab < len(r.opener.Tabs); tab++ {
		_ = r.BookDialog(NextBookTab)
	}
	if r.opener.Tab != LibrariesTab || len(r.opener.Libraries) != 1 ||
		r.opener.Libraries[0].Path != root {
		t.Fatalf("libraries tab state: tab=%v tabs=%v libraries=%+v, want fixture %q",
			r.opener.Tab, r.opener.Tabs, r.opener.Libraries, root)
	}

	type screenStateSnapshot struct {
		loadingPresent       bool
		loadingFrame         int
		loadingCancelPresent bool
		loadingTimerPresent  bool
		pending              bool
		timerPresent         bool
		openerActive         bool
		openerTab            BookTab
	}
	snapshotState := func(screen *LibrarySearchPresenter, loading *LibraryLoading) screenStateSnapshot {
		snap := screenStateSnapshot{
			openerActive: r.opener.Active,
			openerTab:    r.opener.Tab,
		}
		if screen == nil {
			return snap
		}
		snap.loadingPresent = screen.Loading != nil
		if loading == nil {
			loading = screen.Loading
		}
		if loading != nil {
			snap.loadingFrame = loading.Frame
			snap.loadingCancelPresent = loading.Cancel != nil
			snap.loadingTimerPresent = loading.Timer != nil
		}
		snap.pending = screen.Pending
		snap.timerPresent = screen.Timer != nil
		return snap
	}
	type openOutcome struct {
		err               error
		screen            *LibrarySearchPresenter
		loading           *LibraryLoading
		frame             int
		query             string
		mode              LibrarySearchMode
		pending           bool
		indexErr          error
		resultsEmpty      bool
		resultsSummary    string
		sourceIsDirectory bool
		sourceType        string
	}
	openNow := func() openOutcome {
		out := openOutcome{err: terminalForTest(&r).selectBook(g), screen: r.libraryScreen}
		if out.screen != nil {
			out.loading = out.screen.Loading
			if out.loading != nil {
				out.frame = out.loading.Frame
			}
			out.query = out.screen.Query
			out.mode = out.screen.Mode
			out.pending = out.screen.Pending
			out.indexErr = out.screen.IndexErr
			out.resultsEmpty = reflect.DeepEqual(out.screen.Results, LibrarySearchResult{})
			out.resultsSummary = fmt.Sprintf("%+v", out.screen.Results)
			_, out.sourceIsDirectory = out.screen.Source.(*library.Directory)
			out.sourceType = fmt.Sprintf("%T", out.screen.Source)
		}
		return out
	}
	checkOpen := func(label string, out openOutcome) (*LibrarySearchPresenter, *LibraryLoading) {
		t.Helper()
		if out.err != nil {
			t.Fatalf("%s: selectBook: %v", label, out.err)
		}
		if out.screen == nil {
			t.Fatalf("%s: selectBook did not open the library screen", label)
		}
		if out.loading == nil || out.frame != 0 {
			t.Fatalf("%s: openLibraryScreen loading = %t frame=%d, want frame 0 started before any query",
				label, out.loading != nil, out.frame)
		}
		if out.query != "" || out.mode != LibrarySearchAll || out.pending ||
			out.indexErr != nil || !out.resultsEmpty {
			t.Fatalf("%s: opened screen state query=%q mode=%v pending=%t indexErr=%v results=%s",
				label, out.query, out.mode, out.pending, out.indexErr, out.resultsSummary)
		}
		return out.screen, out.loading
	}

	gate, blockedDone := blockLibraryDirectoryIndex(t, &r, root)
	gates = append(gates, gate)
	firstOpen := openNow()
	first, firstLoading := checkOpen("first open", firstOpen)
	if !firstOpen.sourceIsDirectory {
		t.Fatalf("first open source %s, want *library.Directory", firstOpen.sourceType)
	}

	loop = startRealGUILoop(g)
	type completionSnapshot struct {
		completed        bool
		query            string
		pending          bool
		indexErr         error
		resultsErr       error
		resultsTotal     int
		resultsBookCount int
		resultsSummary   string
	}
	waitCompleted := func(label string, screen *LibrarySearchPresenter, loading *LibraryLoading) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			snap := realGUIUpdate(t, g, loop, label+" completion", func() completionSnapshot {
				s := r.libraryScreen
				if s == nil || s != screen || s.Loading != nil || s.IndexErr != nil || s.Pending {
					return completionSnapshot{}
				}
				directory, ok := s.Source.(*library.Directory)
				if !ok {
					return completionSnapshot{}
				}
				status := directory.Status()
				if !status.Indexed || status.BookCount != 1 {
					return completionSnapshot{}
				}
				return completionSnapshot{
					completed:        true,
					query:            s.Query,
					pending:          s.Pending,
					indexErr:         s.IndexErr,
					resultsErr:       s.Results.Err,
					resultsTotal:     s.Results.Total,
					resultsBookCount: len(s.Results.Books),
					resultsSummary:   fmt.Sprintf("%+v", s.Results),
				}
			})
			if snap.completed {
				if loading == nil {
					t.Fatalf("%s: missing original loading state", label)
				}
				if snap.query != "" || snap.pending || snap.indexErr != nil ||
					snap.resultsErr != nil || snap.resultsTotal != 0 || snap.resultsBookCount != 0 {
					t.Fatalf("%s: completion changed query/search state: query=%q pending=%t indexErr=%v results=%s",
						label, snap.query, snap.pending, snap.indexErr, snap.resultsSummary)
				}
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s completion", label)
			}
			time.Sleep(2 * time.Millisecond)
		}
	}
	type loadingViewSnapshot struct {
		active bool
		pane   libraryRenderedPane
	}
	waitLoadingPainted := func(label string, screen *LibrarySearchPresenter, loading *LibraryLoading) loadingViewSnapshot {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		var snap loadingViewSnapshot
		for {
			snap = realGUIUpdate(t, g, loop, label+" painted snapshot", func() loadingViewSnapshot {
				s := r.libraryScreen
				out := loadingViewSnapshot{}
				if s != nil && s == screen && s.Loading == loading && !s.IndexStatus.Indexed {
					out.active = true
				}
				out.pane = sampleLibraryRenderedPane(g)
				return out
			})
			if !snap.active || libraryRenderedPaneShowsLoading(snap.pane, theme) {
				return snap
			}
			if time.Now().After(deadline) {
				return snap
			}
			time.Sleep(2 * time.Millisecond)
		}
	}

	firstLoadingSnap := waitLoadingPainted("first loading", first, firstLoading)
	if !firstLoadingSnap.active {
		t.Fatal("first loading state changed before its painted frame could be sampled")
	}
	assertRenderedLibraryLoadingIndicator(t, "first loading", firstLoadingSnap.pane, theme)

	gate.releaseNow()
	select {
	case err := <-blockedDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("held directory scan returned %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out releasing held directory scan")
	}

	waitPaintedResults := func(label string, ready func(libraryGuideViewSnapshot) bool) libraryGuideViewSnapshot {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		var snap libraryGuideViewSnapshot
		for {
			snap = realGUIUpdate(t, g, loop, label+" painted snapshot", func() libraryGuideViewSnapshot {
				return snapshotLibraryGuideView(g, &r)
			})
			if snap.viewPresent && ready(snap) {
				return snap
			}
			if time.Now().After(deadline) {
				return snap
			}
			time.Sleep(2 * time.Millisecond)
		}
	}
	waitGuideSnapshot := func(label string) libraryGuideViewSnapshot {
		t.Helper()
		return waitPaintedResults(label, func(snap libraryGuideViewSnapshot) bool {
			return libraryGuideRowsMatch(snap.lines, snap.columns, snap.rows, 1)
		})
	}
	assertGuideSnapshot := func(label string, snap libraryGuideViewSnapshot) {
		t.Helper()
		if !snap.viewPresent {
			t.Fatalf("%s: painted results view missing", label)
		}
		assertRenderedLibraryGuideCells(t, label, snap.pane, theme, 1)
		text := strings.Join(snap.lines, "\n")
		if strings.Contains(text, "No results") || strings.Contains(text, "Loading") {
			t.Errorf("%s: guide pane = %q, must not contain No results or Loading", label, text)
		}
		if snap.currentView != LibrarySearchPane {
			t.Errorf("%s: current view = %q, want %q", label, snap.currentView, LibrarySearchPane)
		}
		if !snap.cursor {
			t.Errorf("%s: GUI cursor is not focused on the search input", label)
		}
		if snap.inputCursor != [2]int{9, 0} {
			t.Errorf("%s: search cursor = %v, want [9 0]", label, snap.inputCursor)
		}
		if snap.query != "" {
			t.Errorf("%s: query = %q, want blank", label, snap.query)
		}
	}

	waitCompleted("first open", first, firstLoading)
	firstGuide := waitGuideSnapshot("first guide")
	assertGuideSnapshot("first guide", firstGuide)

	writeRealGUIInput(t, master, "zzz", "type unmatched query")
	waitRealGUI(t, g, loop, "unmatched query no results", func() bool {
		s := r.libraryScreen
		return s != nil && s.Query == "zzz" && !s.Pending && s.Loading == nil &&
			s.IndexErr == nil && s.Results.Err == nil && len(s.Results.Books) == 0
	})
	unmatchedSnap := waitPaintedResults("unmatched No results", func(snap libraryGuideViewSnapshot) bool {
		return strings.Contains(strings.Join(snap.lines, "\n"), "No results")
	})
	assertRenderedLibraryNoResults(t, "unmatched query", unmatchedSnap.pane)

	writeRealGUIInput(t, master, strings.Repeat("\x7f", len("zzz")), "clear unmatched query")
	waitRealGUI(t, g, loop, "unmatched query cleared", func() bool {
		s := r.libraryScreen
		return s != nil && s.Query == "" && !s.Pending && s.Loading == nil && s.IndexErr == nil
	})
	clearedGuide := waitGuideSnapshot("cleared guide")
	assertGuideSnapshot("cleared guide", clearedGuide)

	var escapeFirstErr error
	realGUIUpdate(t, g, loop, "close first", func() bool {
		escapeFirstErr = terminalForTest(&r).escapeLibraryScreen(g)
		return true
	})
	if escapeFirstErr != nil {
		t.Fatal(escapeFirstErr)
	}
	waitRealGUI(t, g, loop, "first closed", func() bool {
		return r.libraryScreen == nil
	})
	closedFirst := realGUIUpdate(t, g, loop, "first closed state", func() screenStateSnapshot {
		return snapshotState(first, firstLoading)
	})
	if closedFirst.loadingPresent || closedFirst.loadingCancelPresent ||
		closedFirst.loadingTimerPresent || closedFirst.pending || closedFirst.timerPresent {
		t.Fatalf("Esc left first screen state: loading=%t frame=%d cancel=%t timer=%t pending=%t searchTimer=%t",
			closedFirst.loadingPresent, closedFirst.loadingFrame,
			closedFirst.loadingCancelPresent, closedFirst.loadingTimerPresent,
			closedFirst.pending, closedFirst.timerPresent)
	}
	if !closedFirst.openerActive || closedFirst.openerTab != LibrariesTab {
		t.Fatalf("Esc lost registry tab state: active=%t tab=%v",
			closedFirst.openerActive, closedFirst.openerTab)
	}

	secondGate, secondBlockedDone := blockLibraryDirectoryIndex(t, &r, root)
	gates = append(gates, secondGate)
	secondOpen := realGUIUpdate(t, g, loop, "reopen", func() openOutcome {
		return openNow()
	})
	second, secondLoading := checkOpen("reopen", secondOpen)
	if second == first || secondLoading == firstLoading {
		t.Fatal("reopen reused the previous screen or loading state")
	}
	oldFirst := realGUIUpdate(t, g, loop, "reopen old state", func() screenStateSnapshot {
		return snapshotState(first, firstLoading)
	})
	if oldFirst.loadingPresent || oldFirst.loadingCancelPresent ||
		oldFirst.loadingTimerPresent || oldFirst.pending || oldFirst.timerPresent {
		t.Fatalf("reopen changed old screen state: loading=%t frame=%d cancel=%t timer=%t pending=%t searchTimer=%t",
			oldFirst.loadingPresent, oldFirst.loadingFrame,
			oldFirst.loadingCancelPresent, oldFirst.loadingTimerPresent,
			oldFirst.pending, oldFirst.timerPresent)
	}
	reentryLoading := waitLoadingPainted("reentry loading", second, secondLoading)
	if !reentryLoading.active {
		t.Fatal("reentry loading state changed before its painted frame could be sampled")
	}
	assertRenderedLibraryLoadingIndicator(t, "reentry loading", reentryLoading.pane, theme)
	secondGate.releaseNow()
	select {
	case err := <-secondBlockedDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("held reentry directory scan returned %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out releasing held reentry directory scan")
	}
	waitCompleted("reopen", second, secondLoading)
	reentryGuide := waitGuideSnapshot("reentry guide")
	assertGuideSnapshot("reentry guide", reentryGuide)

	var escapeSecondErr error
	realGUIUpdate(t, g, loop, "close reentry", func() bool {
		escapeSecondErr = terminalForTest(&r).escapeLibraryScreen(g)
		return true
	})
	if escapeSecondErr != nil {
		t.Fatal(escapeSecondErr)
	}
	waitRealGUI(t, g, loop, "reentry closed", func() bool {
		return r.libraryScreen == nil
	})
	closedReentry := realGUIUpdate(t, g, loop, "reentry closed state", func() screenStateSnapshot {
		return snapshotState(second, secondLoading)
	})
	if closedReentry.loadingPresent || closedReentry.loadingCancelPresent ||
		closedReentry.loadingTimerPresent || closedReentry.pending || closedReentry.timerPresent {
		t.Fatalf("Esc left reentry screen state: loading=%t frame=%d cancel=%t timer=%t pending=%t searchTimer=%t",
			closedReentry.loadingPresent, closedReentry.loadingFrame,
			closedReentry.loadingCancelPresent, closedReentry.loadingTimerPresent,
			closedReentry.pending, closedReentry.timerPresent)
	}
}

func testLibraryLoadingRealGUISweepColors(t *testing.T) {
	configDir, stateDir, homeDir := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", configDir)
	t.Setenv("XDG_STATE_HOME", stateDir)
	t.Setenv("HOME", homeDir)
	t.Setenv("LOCALAPPDATA", filepath.Join(homeDir, "local"))
	t.Setenv("USERPROFILE", homeDir)

	r := AppPresenter{
		workingDir: homeDir,
		startDir:   homeDir,
		themeIndex: ThemeIndexForID(DefaultThemeID),
	}
	theme := r.activeTheme()
	if theme.FocusColor == theme.FooterText || theme.FocusColor == theme.FooterBackground ||
		theme.FooterText == theme.FooterBackground {
		t.Fatalf("theme colors are not distinct: focus=%d footer fg=%d bg=%d",
			theme.FocusColor, theme.FooterText, theme.FooterBackground)
	}

	log := &libraryScreenCallLog{}
	screen := &LibrarySearchPresenter{Source: libraryLoadingSource(log, nil)}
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
		screen.CancelSearch()
		screen.CancelIndex()
	})

	g, err := gocui.NewGui(gocui.Output256)
	if err != nil {
		t.Fatalf("gocui.NewGui: %v", err)
	}
	defer g.Close()

	terminalWidth, terminalHeight := g.Size()
	_, _, screenWidth, screenHeight, ok := LibraryScreenRect(terminalWidth, terminalHeight)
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
		if screen.Loading == nil {
			t.Fatal("screen has no active loading state")
		}
		if screen.Loading.Sweep != sweep {
			t.Fatalf("loading sweep = %d, want %d", screen.Loading.Sweep, sweep)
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
		x0, y0, x1, y1, err := g.ViewPosition(LibraryResultsView)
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
		frames := []rune(LibraryLoadingFrames)
		glyph := frames[screen.Loading.Frame%len(frames)]
		focus := assertRenderedLibraryLoadingColors(t, cells, width, x0+1, y0+1,
			columns, rows, theme, glyph, label, screen.Loading.Sweep,
			current.name+" tick "+strconv.Itoa(step))
		if previousFocus != nil && reflect.DeepEqual(focus, previousFocus) {
			t.Errorf("%s tick %d accent cells %v did not move from previous %v",
				current.name, step, focus, previousFocus)
		}
		previousFocus = focus
		step++
		if step == len(LibraryLoadingFrames) {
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
		if err := terminalForTest(&r).layout(g); err != nil {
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

func inspectRenderedLibraryLoadingColors(
	cells []termbox.Cell,
	width, originX, originY, columns, rows int,
	theme Theme,
	glyph rune,
	label string,
	sweep uint64,
	sample string,
) ([]int, []string) {
	labelRunes := []rune(label)
	labelCells := len(labelRunes)
	lineCells := 2 + labelCells
	column := max(0, (columns-lineCells)/2)
	row := max(0, (rows-1)/2)
	start := int(sweep%uint64(labelCells+1)) - 1
	var focus []int
	var problems []string
	for y := 0; y < rows; y++ {
		for x := 0; x < columns; x++ {
			cell := cells[(originY+y)*width+originX+x]
			if cell.Bg != termbox.Attribute(theme.FooterBackground) {
				problems = append(problems, fmt.Sprintf("%s: cell (%d,%d) background = %d, want footer background %d",
					sample, x, y, cell.Bg, theme.FooterBackground))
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
					problems = append(problems, fmt.Sprintf("%s: cell (%d,%d) rune = %q, want %q", sample, x, y, cell.Ch, wantCh))
				}
				if cell.Fg != wantFg {
					problems = append(problems, fmt.Sprintf("%s: cell (%d,%d) foreground = %d, want %d", sample, x, y, cell.Fg, wantFg))
				}
				continue
			}
			if cell.Ch != ' ' {
				problems = append(problems, fmt.Sprintf("%s: non-line cell (%d,%d) rune = %q, want space", sample, x, y, cell.Ch))
			}
			if cell.Fg != termbox.Attribute(theme.FooterText) {
				problems = append(problems, fmt.Sprintf("%s: non-line cell (%d,%d) foreground = %d, want footer foreground %d",
					sample, x, y, cell.Fg, theme.FooterText))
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
		problems = append(problems, fmt.Sprintf("%s: accent label cells = %v, want %v", sample, focus, wantFocus))
	}
	return focus, problems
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
	focus, problems := inspectRenderedLibraryLoadingColors(cells, width, originX, originY, columns, rows,
		theme, glyph, label, sweep, sample)
	for _, problem := range problems {
		t.Errorf("%s", problem)
	}
	return focus
}

func libraryRenderedPaneShowsLoading(pane libraryRenderedPane, theme Theme) bool {
	if !pane.ok {
		return false
	}
	const loadingLabel = "Loading"
	frames := []rune(LibraryLoadingFrames)
	for _, glyph := range frames {
		for sweep := uint64(0); sweep <= uint64(len(loadingLabel)); sweep++ {
			_, problems := inspectRenderedLibraryLoadingColors(pane.cells, pane.width, pane.originX, pane.originY,
				pane.columns, pane.rows, theme, glyph, loadingLabel, sweep, "loading")
			if len(problems) == 0 {
				return true
			}
		}
	}
	return false
}

func assertRenderedLibraryLoadingIndicator(t *testing.T, label string, pane libraryRenderedPane, theme Theme) {
	t.Helper()
	if !pane.ok {
		t.Fatalf("%s: painted results pane unavailable", label)
	}
	if libraryRenderedPaneShowsLoading(pane, theme) {
		return
	}
	lines := libraryRenderedPaneLines(pane)
	t.Fatalf("%s: painted results pane does not show a centered %q indicator: %q",
		label, "Loading", strings.Join(lines, "\n"))
}

type libraryCacheScreenSnapshot struct {
	screenPresent bool
	directory     *library.Directory
	status        library.IndexStatus
	query         string
	mode          LibrarySearchMode
	order         library.BookOrder
	loading       bool
	pending       bool
	timer         bool
	indexErr      error
	resultsErr    error
	bookTitles    []string
	paneText      string
}

func snapshotLibraryCacheScreen(r *AppPresenter, g *gocui.Gui) libraryCacheScreenSnapshot {
	snap := libraryCacheScreenSnapshot{}
	screen := r.libraryScreen
	if screen == nil {
		return snap
	}
	snap.screenPresent = true
	if directory, ok := screen.Source.(*library.Directory); ok {
		snap.directory = directory
		snap.status = directory.Status()
	}
	snap.query = screen.Query
	snap.mode = screen.Mode
	snap.order = screen.Order
	snap.loading = screen.Loading != nil
	snap.pending = screen.Pending
	snap.timer = screen.Timer != nil
	snap.indexErr = screen.IndexErr
	snap.resultsErr = screen.Results.Err
	for _, entry := range screen.Results.Books {
		snap.bookTitles = append(snap.bookTitles, entry.Metadata.Title)
	}
	snap.paneText = realGUIFrameText(g, LibraryResultsView)
	return snap
}

func TestTC08_LibraryLoadingRealGUIPTYINPXCache(t *testing.T) {
	if os.Getenv(libraryLoadingRealGUIEnv) == "1" {
		testLibraryLoadingRealGUIPTYINPXCache(t)
		return
	}
	runRealGUITest(t, "TestTC08_LibraryLoadingRealGUIPTYINPXCache", 80, 24,
		[]string{libraryLoadingRealGUIEnv + "=1"}, true)
}

func testLibraryLoadingRealGUIPTYINPXCache(t *testing.T) {
	configDir, stateDir, homeDir := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", configDir)
	t.Setenv("XDG_STATE_HOME", stateDir)
	t.Setenv("HOME", homeDir)
	t.Setenv("LOCALAPPDATA", filepath.Join(homeDir, "local"))
	t.Setenv("USERPROFILE", homeDir)

	master := os.NewFile(3, "pty-master")
	if master == nil {
		t.Fatal("missing PTY master descriptor")
	}
	defer master.Close()

	writeCatalog := func(root, catalogName, fileKey, title, author string) string {
		t.Helper()
		path := filepath.Join(root, catalogName)
		writeTUIZipFile(t, path,
			tuiZipEntry{name: "structure.info", data: []byte("AUTHOR;TITLE;FILE;EXT;FOLDER")},
			tuiZipEntry{name: "catalog.inp", data: []byte(tuiINPXRow(author, title, fileKey, "fb2", ""))},
		)
		return path
	}
	rootA, rootB := t.TempDir(), t.TempDir()
	writeCatalog(rootA, "alpha.inpx", "alpha", "Alpha Cache Book", "Alpha Author")
	catalogB := writeCatalog(rootB, "beta.inpx", "beta", "Beta Cache Book", "Beta Author")
	originalB, err := os.ReadFile(catalogB)
	if err != nil {
		t.Fatal(err)
	}

	registry, err := library.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.Add(context.Background(), rootA, "Alpha Library"); err != nil {
		t.Fatal(err)
	}
	if err := registry.Add(context.Background(), rootB, "Beta Library"); err != nil {
		t.Fatal(err)
	}

	g, err := gocui.NewGui(gocui.Output256)
	if err != nil {
		t.Fatalf("gocui.NewGui: %v", err)
	}
	r := AppPresenter{workingDir: homeDir, startDir: homeDir, themeIndex: ThemeIndexForID(DefaultThemeID)}
	var loop *realGUILoop
	defer func() {
		if loop != nil {
			if stopErr := loop.stop(g); stopErr != nil && !errors.Is(stopErr, gocui.ErrQuit) {
				t.Errorf("stop MainLoop: %v", stopErr)
			}
		}
		if r.libraryScreen != nil {
			r.libraryScreen.CancelSearch()
			r.libraryScreen.CancelIndex()
		}
		g.Close()
	}()
	if err := terminalForTest(&r).bindKeys(g); err != nil {
		t.Fatalf("bindKeys: %v", err)
	}
	loop = startRealGUILoop(g)

	var dialogErr error
	var librariesTabReady bool
	libraryAIndex, libraryBIndex := -1, -1
	realGUIUpdate(t, g, loop, "prepare libraries tab", func() bool {
		dialogErr = terminalForTest(&r).showBookDialog(g, nil)
		if dialogErr != nil {
			return true
		}
		for tab := 0; r.opener.Tab != LibrariesTab && tab < len(r.opener.Tabs); tab++ {
			_ = r.BookDialog(NextBookTab)
		}
		librariesTabReady = r.opener.Active && r.opener.Tab == LibrariesTab
		for index, entry := range r.opener.Libraries {
			if entry.Path == rootA {
				libraryAIndex = index
			}
			if entry.Path == rootB {
				libraryBIndex = index
			}
		}
		return true
	})
	if dialogErr != nil {
		t.Fatalf("showBookDialog: %v", dialogErr)
	}
	if !librariesTabReady || libraryAIndex < 0 || libraryBIndex < 0 {
		t.Fatalf("libraries tab state: active=%t tab=%v libraries=%+v indices=(%d,%d)",
			r.opener.Active, r.opener.Tab, r.opener.Libraries, libraryAIndex, libraryBIndex)
	}

	openScreen := func(label string, index int) {
		t.Helper()
		type outcome struct {
			err     error
			created bool
			loading bool
		}
		got := realGUIUpdate(t, g, loop, label+" open", func() outcome {
			if r.libraryScreen != nil {
				return outcome{err: errors.New("library screen already open")}
			}
			r.opener.Tab = LibrariesTab
			r.opener.LibrariesList = OpenList{Selected: index}
			err := terminalForTest(&r).selectBook(g)
			created := r.libraryScreen != nil
			loading := created && r.libraryScreen.Loading != nil
			return outcome{err: err, created: created, loading: loading}
		})
		if got.err != nil {
			t.Fatalf("%s: selectBook: %v", label, got.err)
		}
		if !got.created {
			t.Fatalf("%s: selectBook did not open a library screen", label)
		}
		if !got.loading {
			t.Fatalf("%s: opened screen did not start loading", label)
		}
	}
	waitReady := func(label string, wantError bool) {
		t.Helper()
		waitRealGUI(t, g, loop, label+" completion", func() bool {
			s := r.libraryScreen
			if s == nil || s.Loading != nil || s.Pending {
				return false
			}
			pane := realGUIFrameText(g, LibraryResultsView)
			if wantError {
				return s.IndexErr != nil && strings.Contains(pane, "invalid INPX")
			}
			return s.IndexErr == nil &&
				!strings.Contains(pane, "Loading") &&
				!strings.Contains(pane, "Reading INPX") &&
				!strings.Contains(pane, "Indexing")
		})
	}
	snapshot := func(label string) libraryCacheScreenSnapshot {
		t.Helper()
		return realGUIUpdate(t, g, loop, label+" snapshot", func() libraryCacheScreenSnapshot {
			return snapshotLibraryCacheScreen(&r, g)
		})
	}
	openAndSnapshot := func(label string, index int, wantError bool) libraryCacheScreenSnapshot {
		t.Helper()
		openScreen(label, index)
		waitReady(label, wantError)
		return snapshot(label)
	}
	closeScreen := func(label string) {
		t.Helper()
		var closeErr error
		realGUIUpdate(t, g, loop, label+" close", func() bool {
			closeErr = terminalForTest(&r).escapeLibraryScreen(g)
			return true
		})
		if closeErr != nil {
			t.Fatalf("%s: escapeLibraryScreen: %v", label, closeErr)
		}
		waitRealGUI(t, g, loop, label+" closed", func() bool {
			return r.libraryScreen == nil
		})
	}

	firstA := openAndSnapshot("first open alpha", libraryAIndex, false)
	if firstA.directory == nil || !firstA.status.Indexed || !firstA.status.INPX || firstA.status.BookCount != 1 {
		t.Fatalf("first alpha snapshot = %+v, want indexed one-book INPX directory", firstA)
	}
	if firstA.query != "" || firstA.mode != LibrarySearchAll || firstA.order != LibraryDefaultOrder ||
		firstA.loading || firstA.pending || firstA.indexErr != nil {
		t.Fatalf("first alpha screen state = %+v, want empty query, default order and completed loading", firstA)
	}
	statusA := firstA.status
	closeScreen("close alpha")

	firstB := openAndSnapshot("first open beta", libraryBIndex, false)
	if firstB.directory == nil || !firstB.status.Indexed || !firstB.status.INPX || firstB.status.BookCount != 1 {
		t.Fatalf("first beta snapshot = %+v, want indexed one-book INPX directory", firstB)
	}
	if firstB.query != "" || firstB.mode != LibrarySearchAll || firstB.order != LibraryDefaultOrder ||
		firstB.loading || firstB.pending || firstB.indexErr != nil {
		t.Fatalf("first beta screen state = %+v, want empty query, default order and completed loading", firstB)
	}
	statusB := firstB.status
	closeScreen("close beta")

	secondA := openAndSnapshot("reenter alpha unchanged", libraryAIndex, false)
	if secondA.status != statusA {
		t.Fatalf("reentered alpha status = %+v, want retained %+v", secondA.status, statusA)
	}
	if secondA.query != "" || secondA.mode != LibrarySearchAll || secondA.order != LibraryDefaultOrder ||
		secondA.loading || secondA.pending || secondA.indexErr != nil {
		t.Fatalf("reentered alpha screen state = %+v, want fresh defaults and removed loading", secondA)
	}
	if strings.Contains(secondA.paneText, "Loading") || strings.Contains(secondA.paneText, "Reading INPX") ||
		strings.Contains(secondA.paneText, "Indexing") {
		t.Fatalf("reentered alpha results pane = %q, want loading removed", secondA.paneText)
	}
	closeScreen("close reentered alpha")

	secondB := openAndSnapshot("reenter beta unchanged", libraryBIndex, false)
	if secondB.status != statusB {
		t.Fatalf("reentered beta status = %+v, want retained %+v", secondB.status, statusB)
	}
	if secondB.query != "" || secondB.mode != LibrarySearchAll || secondB.order != LibraryDefaultOrder ||
		secondB.loading || secondB.pending || secondB.indexErr != nil {
		t.Fatalf("reentered beta screen state = %+v, want fresh defaults and removed loading", secondB)
	}
	if strings.Contains(secondB.paneText, "Loading") || strings.Contains(secondB.paneText, "Reading INPX") ||
		strings.Contains(secondB.paneText, "Indexing") {
		t.Fatalf("reentered beta results pane = %q, want loading removed", secondB.paneText)
	}
	closeScreen("close reentered beta")

	if err := os.WriteFile(catalogB, []byte("not a zip catalog"), 0600); err != nil {
		t.Fatal(err)
	}
	brokenB := openAndSnapshot("reenter beta broken", libraryBIndex, true)
	if brokenB.indexErr == nil || !errors.Is(brokenB.indexErr, library.ErrInvalidINPX) {
		t.Fatalf("broken beta index error = %v, want ErrInvalidINPX", brokenB.indexErr)
	}
	if !strings.Contains(brokenB.paneText, "invalid INPX") {
		t.Fatalf("broken beta results pane = %q, want error text", brokenB.paneText)
	}
	if brokenB.status != statusB {
		t.Fatalf("broken beta status = %+v, want retained %+v", brokenB.status, statusB)
	}

	writeRealGUIInput(t, master, "Beta", "type query on broken beta")
	waitRealGUI(t, g, loop, "broken beta query applied", func() bool {
		s := r.libraryScreen
		return s != nil && s.Query == "Beta"
	})
	queriedBroken := snapshot("broken beta queried")
	if queriedBroken.query != "Beta" {
		t.Fatalf("broken beta query = %q, want Beta", queriedBroken.query)
	}
	if queriedBroken.indexErr == nil || !errors.Is(queriedBroken.indexErr, library.ErrInvalidINPX) {
		t.Fatalf("broken beta index error after query = %v, want ErrInvalidINPX", queriedBroken.indexErr)
	}
	if queriedBroken.loading || queriedBroken.pending || queriedBroken.timer ||
		queriedBroken.resultsErr != nil || len(queriedBroken.bookTitles) != 0 {
		t.Fatalf("broken beta query state = %+v, want no search of retained snapshot", queriedBroken)
	}
	if !strings.Contains(queriedBroken.paneText, "invalid INPX") ||
		strings.Contains(queriedBroken.paneText, "Beta Cache Book") {
		t.Fatalf("broken beta queried results pane = %q, want error and no retained result", queriedBroken.paneText)
	}
	closeScreen("close broken beta")

	if err := os.WriteFile(catalogB, originalB, 0600); err != nil {
		t.Fatal(err)
	}
	restoredB := openAndSnapshot("reenter beta restored", libraryBIndex, false)
	if restoredB.status != statusB {
		t.Fatalf("restored beta status = %+v, want retained %+v", restoredB.status, statusB)
	}
	if restoredB.indexErr != nil {
		t.Fatalf("restored beta index error = %v, want nil", restoredB.indexErr)
	}
	if restoredB.query != "" || restoredB.mode != LibrarySearchAll || restoredB.order != LibraryDefaultOrder ||
		restoredB.loading || restoredB.pending {
		t.Fatalf("restored beta screen state = %+v, want fresh defaults and removed loading", restoredB)
	}
	if strings.Contains(restoredB.paneText, "invalid INPX") || strings.Contains(restoredB.paneText, "Loading") {
		t.Fatalf("restored beta results pane = %q, want error cleared and loading removed", restoredB.paneText)
	}

	writeRealGUIInput(t, master, "Beta", "search restored beta")
	waitRealGUI(t, g, loop, "restored beta search completed", func() bool {
		s := r.libraryScreen
		if s == nil || s.Query != "Beta" || s.Pending || s.Loading != nil ||
			s.IndexErr != nil || s.Results.Err != nil {
			return false
		}
		if len(s.Results.Books) != 1 || s.Results.Books[0].Metadata.Title != "Beta Cache Book" {
			return false
		}
		return strings.Contains(realGUIFrameText(g, LibraryResultsView), "Beta Cache Book")
	})
	searchedB := snapshot("restored beta searched")
	if searchedB.status != statusB {
		t.Fatalf("searched beta status = %+v, want retained %+v", searchedB.status, statusB)
	}
	if searchedB.indexErr != nil || searchedB.resultsErr != nil || searchedB.loading || searchedB.pending ||
		len(searchedB.bookTitles) != 1 || searchedB.bookTitles[0] != "Beta Cache Book" {
		t.Fatalf("restored beta search state = %+v, want one Beta Cache Book result", searchedB)
	}
	if !strings.Contains(searchedB.paneText, "Beta Cache Book") || strings.Contains(searchedB.paneText, "Loading") {
		t.Fatalf("restored beta search results pane = %q, want matching book and no loading", searchedB.paneText)
	}
	closeScreen("close restored beta")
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

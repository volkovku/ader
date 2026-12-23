//go:build linux

package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ader/internal/library"
	"ader/internal/piper"

	"github.com/jroimartin/gocui"
	"github.com/nsf/termbox-go"
	"golang.org/x/sys/unix"
)

const librarySortRealGUIEnv = "ADER_TUI_LIBRARY_SORT_REAL_GUI"

const (
	realGUISortUp         = "\x1bOA"
	realGUISortDown       = "\x1bOB"
	realGUISortRepeatDown = "\x0e" // Ctrl+N single-byte alias bound in this test
	realGUISortEnter      = "\r"
	realGUISortEsc        = "\x1b"
	realGUISortTab        = "\t"
	librarySortSlotSize   = 4
)

var librarySortMenuRows = [...]string{"Author", "Series", "Title"}

func TestTC06_LibrarySortRealGUIEventLoop(t *testing.T) {
	if os.Getenv(librarySortRealGUIEnv) == "1" {
		testLibrarySortRealGUIEventLoop(t)
		return
	}
	runRealGUITest(t, "TestTC06_LibrarySortRealGUIEventLoop", 80, 24,
		[]string{librarySortRealGUIEnv + "=1"}, true)
}

type librarySortCountSource struct {
	LibraryScreenSource
	calls  atomic.Int64
	orders [librarySortSlotSize]atomic.Int64
	scopes [librarySortSlotSize]atomic.Int64
}

func (s *librarySortCountSource) FindBooks(ctx context.Context, text string, scope library.BookScope, order library.BookOrder) ([]library.Entry, int, error) {
	s.calls.Add(1)
	if order >= 0 && int(order) < len(s.orders) {
		s.orders[order].Add(1)
	}
	if scope >= 0 && int(scope) < len(s.scopes) {
		s.scopes[scope].Add(1)
	}
	return s.LibraryScreenSource.FindBooks(ctx, text, scope, order)
}

type librarySortShortcutResult struct {
	snapshot librarySortRealGISnapshot
	err      error
}

type librarySortRealGISnapshot struct {
	screenPresent    bool
	query            string
	mode             LibrarySearchMode
	order            library.BookOrder
	resultsFocused   bool
	pending          bool
	loading          bool
	indexErr         bool
	resultsErr       bool
	books            []string
	names            []string
	groupName        string
	selection        OpenList
	selectedPresent  bool
	selectedID       library.EntryID
	selectedKey      string
	menuOpen         bool
	menuSelected     library.BookOrder
	currentView      string
	cursor           bool
	width, height    int
	sortViewPresent  bool
	sortFramePresent bool
	sortViewPos      [4]int
	sortFramePos     [4]int
	sortViewBuffer   string
	sortFrameBuffer  string
	searchFrame      string
	resultsFrame     string
	helpOpen         bool
	openerActive     bool
	themePicker      bool
	libraryAdd       bool
	narrationJob     bool
	findCalls        int64
	findOrders       [librarySortSlotSize]int64
	findScopes       [librarySortSlotSize]int64
}

type realGUILoop struct {
	done chan struct{}
	err  error
}

func startRealGUILoop(g *gocui.Gui) *realGUILoop {
	loop := &realGUILoop{done: make(chan struct{})}
	go func() {
		loop.err = g.MainLoop()
		close(loop.done)
	}()
	return loop
}

func (loop *realGUILoop) stop(g *gocui.Gui) error {
	select {
	case <-loop.done:
		return loop.err
	default:
	}
	g.Update(func(*gocui.Gui) error { return gocui.ErrQuit })
	select {
	case <-loop.done:
		return loop.err
	case <-time.After(5 * time.Second):
		return errors.New("timed out stopping MainLoop")
	}
}

func realGUIUpdate[T any](t *testing.T, g *gocui.Gui, loop *realGUILoop, label string, fn func() T) T {
	t.Helper()
	result := make(chan T, 1)
	g.Update(func(*gocui.Gui) error {
		result <- fn()
		return nil
	})
	select {
	case value := <-result:
		return value
	case <-loop.done:
		t.Fatalf("%s: MainLoop stopped unexpectedly: %v", label, loop.err)
	case <-time.After(5 * time.Second):
		t.Fatalf("%s: timed out waiting for MainLoop update", label)
	}
	var zero T
	return zero
}

func waitRealGUI(t *testing.T, g *gocui.Gui, loop *realGUILoop, label string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if realGUIUpdate(t, g, loop, label, condition) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", label)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func realGUIFrameText(g *gocui.Gui, name string) string {
	view, err := g.View(name)
	if err != nil {
		return ""
	}
	return strings.Join(view.BufferLines(), "\n")
}

func snapshotLibrarySortRealGUI(r *AppPresenter, g *gocui.Gui, counts *librarySortCountSource) librarySortRealGISnapshot {
	snap := librarySortRealGISnapshot{
		cursor:       g.Cursor,
		helpOpen:     r.HelpOpen,
		openerActive: r.opener.Active,
		themePicker:  r.themePicker != nil,
		libraryAdd:   r.opener.LibraryAdd != nil,
		narrationJob: r.narration.Job != nil,
		findCalls:    counts.calls.Load(),
	}
	snap.width, snap.height = g.Size()
	if current := g.CurrentView(); current != nil {
		snap.currentView = current.Name()
	}
	for index := range snap.findOrders {
		snap.findOrders[index] = counts.orders[index].Load()
		snap.findScopes[index] = counts.scopes[index].Load()
	}
	snap.sortViewPos, snap.sortViewPresent = realGUIViewPosition(g, LibrarySortPane)
	snap.sortFramePos, snap.sortFramePresent = realGUIViewPosition(g, LibrarySortPane+"-frame")
	snap.sortViewBuffer = realGUIFrameText(g, LibrarySortPane)
	snap.sortFrameBuffer = realGUIFrameText(g, LibrarySortPane+"-frame")
	snap.searchFrame = realGUIFrameText(g, LibrarySearchPane+"-frame")
	snap.resultsFrame = realGUIFrameText(g, LibraryResultsView+"-frame")

	screen := r.libraryScreen
	if screen == nil {
		return snap
	}
	snap.screenPresent = true
	snap.query = screen.Query
	snap.mode = screen.Mode
	snap.order = screen.Order
	snap.resultsFocused = screen.ResultsFocused
	snap.pending = screen.Pending
	snap.loading = screen.Loading != nil
	snap.indexErr = screen.IndexErr != nil
	snap.resultsErr = screen.Results.Err != nil
	snap.selection = screen.Selection
	snap.books = make([]string, len(screen.Results.Books))
	for index := range screen.Results.Books {
		snap.books[index] = screen.Results.Books[index].ID.Key
	}
	snap.names = slices.Clone(screen.Results.Names)
	if screen.Group != nil {
		snap.groupName = screen.Group.Name
	}
	if entry, ok := screen.SelectedBook(); ok {
		snap.selectedPresent = true
		snap.selectedID = entry.ID
		snap.selectedKey = entry.ID.Key
	}
	if screen.SortMenu != nil {
		snap.menuOpen = true
		snap.menuSelected = screen.SortMenu.Selected
	}
	return snap
}

func realGUIViewPosition(g *gocui.Gui, name string) ([4]int, bool) {
	x0, y0, x1, y1, err := g.ViewPosition(name)
	if err != nil {
		return [4]int{}, false
	}
	return [4]int{x0, y0, x1, y1}, true
}

func writeRealGUIInput(t *testing.T, master *os.File, input, label string) {
	t.Helper()
	if _, err := master.Write([]byte(input)); err != nil {
		t.Fatalf("%s: write PTY input: %v", label, err)
	}
}

// sendRealGUIRepeatedKey writes a single-byte key once per PTY write and waits
// for each key to be applied before sending the next. Bulk navigation never
// puts a multi-byte terminal escape sequence on the PTY, so a read boundary
// cannot split one mid-escape. Individual arrow-key checks still exercise the
// real escape sequences.
func sendRealGUIRepeatedKey(
	t *testing.T,
	g *gocui.Gui,
	loop *realGUILoop,
	master *os.File,
	key string,
	count int,
	label string,
	processed func(done int) bool,
) {
	t.Helper()
	if count <= 0 {
		return
	}
	if len(key) != 1 {
		t.Fatalf("%s: repeated key %q must be a single-byte key", label, key)
	}
	for sent := 1; sent <= count; sent++ {
		step := fmt.Sprintf("%s %d/%d", label, sent, count)
		writeRealGUIInput(t, master, key, step)
		done := sent
		waitRealGUI(t, g, loop, step, func() bool {
			return processed(done)
		})
	}
}

func setRealGUITerminalSize(t *testing.T, columns, rows int) {
	t.Helper()
	if err := unix.IoctlSetWinsize(int(os.Stdin.Fd()), unix.TIOCSWINSZ, &unix.Winsize{
		Row: uint16(rows),
		Col: uint16(columns),
	}); err != nil {
		t.Fatalf("resize terminal to %dx%d: %v", columns, rows, err)
	}
}

func assertRealGUISortMenuGeometry(t *testing.T, label string, snap librarySortRealGISnapshot) {
	t.Helper()
	if !snap.menuOpen {
		t.Fatalf("%s: sort menu is not open", label)
	}
	width := min(34, snap.width)
	height := 5
	x, y := (snap.width-width)/2, (snap.height-height)/2
	wantView := [4]int{x, y, x + width - 1, y + height - 1}
	wantFrame := [4]int{x - 1, y - 1, x + width, y + height}
	if !snap.sortViewPresent || snap.sortViewPos != wantView {
		t.Fatalf("%s: sort view position = %v (present=%t), want %v centered in %dx%d",
			label, snap.sortViewPos, snap.sortViewPresent, wantView, snap.width, snap.height)
	}
	if !snap.sortFramePresent || snap.sortFramePos != wantFrame {
		t.Fatalf("%s: sort frame position = %v (present=%t), want %v centered in %dx%d",
			label, snap.sortFramePos, snap.sortFramePresent, wantFrame, snap.width, snap.height)
	}
	if !strings.Contains(snap.sortFrameBuffer, "[Sort by]") {
		t.Errorf("%s: sort frame = %q, want title [Sort by]", label, snap.sortFrameBuffer)
	}
	if !strings.Contains(snap.sortFrameBuffer, "Enter") || !strings.Contains(snap.sortFrameBuffer, "Esc") {
		t.Errorf("%s: sort footer = %q, want Enter and Esc hints", label, snap.sortFrameBuffer)
	}
	var rows []string
	for _, line := range strings.Split(snap.sortViewBuffer, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			rows = append(rows, trimmed)
		}
	}
	if !slices.Equal(rows, librarySortMenuRows[:]) {
		t.Errorf("%s: sort rows = %q, want exactly %q", label, rows, librarySortMenuRows)
	}
}

type librarySortMenuRender struct {
	ok       bool
	rows     []string
	selected []bool
}

func sampleRealGUISortMenu(g *gocui.Gui) librarySortMenuRender {
	width, height := termbox.Size()
	if width <= 0 || height <= 0 {
		return librarySortMenuRender{}
	}
	x0, y0, x1, y1, err := g.ViewPosition(LibrarySortPane)
	if err != nil {
		return librarySortMenuRender{}
	}
	columns, rows := x1-x0-1, y1-y0-1
	if columns <= 0 || rows != len(librarySortMenuRows) {
		return librarySortMenuRender{}
	}
	buffer := termbox.CellBuffer()
	if len(buffer) < width*height {
		return librarySortMenuRender{}
	}
	render := librarySortMenuRender{
		ok:       true,
		rows:     make([]string, 0, rows),
		selected: make([]bool, 0, rows),
	}
	for row := 0; row < rows; row++ {
		var text strings.Builder
		highlighted := false
		for column := 0; column < columns; column++ {
			cell := buffer[(y0+1+row)*width+(x0+1+column)]
			text.WriteRune(cell.Ch)
			if cell.Fg&termbox.AttrReverse != 0 {
				highlighted = true
			}
		}
		render.rows = append(render.rows, strings.TrimSpace(text.String()))
		render.selected = append(render.selected, highlighted)
	}
	return render
}

func waitRealGUISortMenuRendered(t *testing.T, g *gocui.Gui, loop *realGUILoop, label string, selectedRow int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		render := realGUIUpdate(t, g, loop, label, func() librarySortMenuRender {
			return sampleRealGUISortMenu(g)
		})
		if render.ok && slices.Equal(render.rows, librarySortMenuRows[:]) {
			for row, highlighted := range render.selected {
				if want := row == selectedRow; highlighted != want {
					t.Errorf("%s: rendered row %q highlighted=%t, want selected row %d only",
						label, render.rows[row], highlighted, selectedRow)
				}
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: rendered menu = %+v, want rows %q with row %d highlighted",
				label, render, librarySortMenuRows, selectedRow)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func assertRealGUISortNoSourceOrder(t *testing.T, label string, snap librarySortRealGISnapshot) {
	t.Helper()
	if snap.findOrders[library.BookOrderSource] != 0 {
		t.Fatalf("%s: Source order calls = %d, want none", label, snap.findOrders[library.BookOrderSource])
	}
}

func testLibrarySortRealGUIEventLoop(t *testing.T) {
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
	writeLibrarySortFixture(t, root)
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
	r := AppPresenter{
		workingDir: root,
		startDir:   root,
		themeIndex: ThemeIndexForID(DefaultThemeID),
		narration:  narration{Engine: piper.Engine{Model: "test"}},
	}
	var loop *realGUILoop
	defer func() {
		if loop != nil {
			stopErr := loop.stop(g)
			select {
			case <-loop.done:
				if stopErr != nil && !errors.Is(stopErr, gocui.ErrQuit) {
					t.Errorf("stop MainLoop: %v", stopErr)
				}
			default:
				// The isolated child must not touch a live GUI it could not join.
				fmt.Fprintf(os.Stderr, "stop MainLoop: %v\n", stopErr)
				os.Exit(1)
			}
		}
		if r.libraryScreen != nil {
			r.libraryScreen.CancelSearch()
			r.libraryScreen.CancelIndex()
		}
		g.Close()
	}()
	if !r.narration.Engine.Available() {
		t.Fatal("narration engine must be available for the wildcard s binding")
	}
	if err := terminalForTest(&r).bindKeys(g); err != nil {
		t.Fatalf("bindKeys: %v", err)
	}
	// Bulk navigation needs a single-byte key so a PTY read boundary cannot
	// split a multi-byte arrow sequence mid-escape. The real arrow bindings are
	// exercised individually; this test-only Ctrl+N alias repeats Down.
	if err := g.SetKeybinding(LibrarySearchPane, gocui.KeyCtrlN, gocui.ModNone, func(g *gocui.Gui, _ *gocui.View) error {
		if s := r.libraryScreen; s != nil && s.SortMenu == nil {
			if s.BookMode() && !s.ResultsFocused {
				if s.ResultCount() > 0 {
					s.ResultsFocused = true
				}
			} else {
				s.Move(1)
			}
			if g != nil {
				g.Cursor = !s.ResultsFocused
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("bind repeated navigation key: %v", err)
	}
	if err := terminalForTest(&r).showBookDialog(g, nil); err != nil {
		t.Fatalf("showBookDialog: %v", err)
	}
	if !r.opener.Active {
		t.Fatal("book dialog did not open for the registered INPX fixture")
	}
	for tab := 0; r.opener.Tab != LibrariesTab && tab < len(r.opener.Tabs); tab++ {
		_ = r.BookDialog(NextBookTab)
	}
	if r.opener.Tab != LibrariesTab || len(r.opener.Libraries) != 1 {
		t.Fatalf("libraries tab state: tab=%v libraries=%+v", r.opener.Tab, r.opener.Libraries)
	}
	if err := terminalForTest(&r).selectBook(g); err != nil {
		t.Fatalf("selectBook: %v", err)
	}
	screen := r.libraryScreen
	if screen == nil {
		t.Fatal("selectBook did not open the library screen")
	}
	counts := &librarySortCountSource{LibraryScreenSource: screen.Source}
	screen.Source = counts

	loop = startRealGUILoop(g)

	waitRealGUI(t, g, loop, "library indexed", func() bool {
		s := r.libraryScreen
		return s != nil && s.Loading == nil && s.IndexErr == nil && !s.Pending
	})
	initial := realGUIUpdate(t, g, loop, "initial snapshot", func() librarySortRealGISnapshot {
		return snapshotLibrarySortRealGUI(&r, g, counts)
	})
	if !initial.screenPresent || initial.query != "" || initial.mode != LibrarySearchAll ||
		initial.order != library.BookOrderAuthor || initial.resultsFocused || initial.menuOpen ||
		initial.selection != (OpenList{}) || initial.loading || initial.pending ||
		initial.currentView != LibrarySearchPane || !initial.cursor || initial.findCalls != 0 {
		t.Fatalf("initial library state = %+v, want query focus, author default order, no requests", initial)
	}
	assertRealGUISortNoSourceOrder(t, "initial", initial)
	if !strings.Contains(initial.searchFrame, "[All] [Authors] [Series] [Title]") {
		t.Errorf("initial search frame = %q, want English tabs All/Authors/Series/Title", initial.searchFrame)
	}
	if !strings.Contains(initial.resultsFrame, "[Books]") {
		t.Errorf("initial results frame = %q, want [Books]", initial.resultsFrame)
	}

	authorKeys := librarySortAuthorKeys()
	seriesKeys := librarySortSeriesKeys()
	titleKeys := librarySortTitleKeys()
	exactKey := librarySortExactKey
	cappedTitle := fmt.Sprintf("[Books] %d · %d shown", librarySortExactCount+3, library.SearchResultLimit)
	cappedTitleCells := PaneCells(cappedTitle)

	// The wildcard narration s binding is active. Typing s in the query focus
	// must insert exactly one literal s and leave sort state alone.
	writeRealGUIInput(t, master, "s", "literal s")
	waitRealGUI(t, g, loop, "literal s query", func() bool {
		s := r.libraryScreen
		return s != nil && s.Query != ""
	})
	snap := realGUIUpdate(t, g, loop, "literal s snapshot", func() librarySortRealGISnapshot {
		return snapshotLibrarySortRealGUI(&r, g, counts)
	})
	if snap.query != "s" {
		t.Fatalf("query after one typed s = %q, want %q", snap.query, "s")
	}
	if snap.order != library.BookOrderAuthor || snap.resultsFocused || snap.menuOpen ||
		snap.narrationJob || snap.helpOpen || snap.currentView != LibrarySearchPane || !snap.cursor {
		t.Fatalf("literal s changed sort/reader state: %+v", snap)
	}
	assertRealGUISortNoSourceOrder(t, "literal s", snap)
	waitRealGUI(t, g, loop, "literal s results", func() bool {
		s := r.libraryScreen
		return s != nil && !s.Pending && s.Results.Err == nil && len(s.Results.Books) > 0
	})

	writeRealGUIInput(t, master, "ort", "finish sort query")
	waitRealGUI(t, g, loop, "sorted query results", func() bool {
		s := r.libraryScreen
		return s != nil && s.Query == "sort" && !s.Pending && s.Results.Err == nil &&
			len(s.Results.Books) == library.SearchResultLimit &&
			s.Results.Books[0].ID.Key == librarySortLateKey() &&
			strings.Contains(realGUIFrameText(g, LibraryResultsView+"-frame"), "Down List")
	})
	snap = realGUIUpdate(t, g, loop, "author results snapshot", func() librarySortRealGISnapshot {
		return snapshotLibrarySortRealGUI(&r, g, counts)
	})
	if snap.order != library.BookOrderAuthor || snap.resultsFocused || snap.menuOpen ||
		!slices.Equal(snap.books, authorKeys) || !slices.Contains(snap.books, librarySortLateKey()) {
		t.Fatalf("author results = order %d focused=%t menu=%t keys=%v, want author default %v",
			snap.order, snap.resultsFocused, snap.menuOpen, snap.books, authorKeys)
	}
	if snap.selection != (OpenList{}) || snap.currentView != LibrarySearchPane || !snap.cursor ||
		snap.findCalls != 2 || snap.findOrders[library.BookOrderAuthor] != 2 ||
		snap.findScopes[library.BookScopeAll] != 2 {
		t.Fatalf("author query state = %+v, want query focus and two author searches", snap)
	}
	assertRealGUISortNoSourceOrder(t, "author results", snap)
	if !strings.Contains(snap.resultsFrame, cappedTitleCells) {
		t.Errorf("author query results frame = %q, want %q", snap.resultsFrame, cappedTitleCells)
	}
	if strings.Contains(snap.resultsFrame, "Limit: 500") {
		t.Errorf("author query results frame = %q, must not contain Limit: 500", snap.resultsFrame)
	}

	// Down from query focus transfers focus to the currently selected row
	// without advancing past it. Further Down moves to the next row.
	writeRealGUIInput(t, master, realGUISortDown, "focus results")
	waitRealGUI(t, g, loop, "down focus", func() bool {
		s := r.libraryScreen
		return s != nil && s.ResultsFocused &&
			strings.Contains(realGUIFrameText(g, LibraryResultsView+"-frame"), "s Sort")
	})
	snap = realGUIUpdate(t, g, loop, "down focus snapshot", func() librarySortRealGISnapshot {
		return snapshotLibrarySortRealGUI(&r, g, counts)
	})
	if snap.selection.Selected != 0 || !snap.selectedPresent || snap.selectedKey != authorKeys[0] {
		t.Fatalf("Down from query skipped selected row: selection=%+v selected=%q present=%t, want %q",
			snap.selection, snap.selectedKey, snap.selectedPresent, authorKeys[0])
	}
	if snap.query != "sort" || snap.order != library.BookOrderAuthor ||
		snap.currentView != LibrarySearchPane || snap.cursor {
		t.Fatalf("Down focus changed query/order/focus: %+v", snap)
	}
	writeRealGUIInput(t, master, realGUISortDown, "move results down")
	waitRealGUI(t, g, loop, "results selection moved", func() bool {
		s := r.libraryScreen
		return s != nil && s.Selection.Selected == 1
	})
	snap = realGUIUpdate(t, g, loop, "moved results snapshot", func() librarySortRealGISnapshot {
		return snapshotLibrarySortRealGUI(&r, g, counts)
	})
	if !snap.selectedPresent || snap.selectedKey != authorKeys[1] || snap.selection.Selected != 1 {
		t.Fatalf("second Down selected = %q index=%d, want %q index 1",
			snap.selectedKey, snap.selection.Selected, authorKeys[1])
	}

	// s opens the sort menu from the focused book list.
	writeRealGUIInput(t, master, "s", "open sort menu")
	waitRealGUI(t, g, loop, "sort menu open", func() bool {
		s := r.libraryScreen
		return s != nil && s.SortMenu != nil
	})
	snap = realGUIUpdate(t, g, loop, "open menu snapshot", func() librarySortRealGISnapshot {
		return snapshotLibrarySortRealGUI(&r, g, counts)
	})
	if snap.query != "sort" || snap.order != library.BookOrderAuthor || !snap.resultsFocused ||
		snap.selection.Selected != 1 || !snap.menuOpen ||
		snap.menuSelected != library.BookOrderAuthor || snap.currentView != LibrarySortPane || snap.cursor {
		t.Fatalf("opened menu state = %+v, want Author menu focused over unchanged book list", snap)
	}
	if snap.findCalls != 2 {
		t.Fatalf("opening menu changed search calls = %d, want 2", snap.findCalls)
	}
	assertRealGUISortMenuGeometry(t, "open 80x24", snap)
	waitRealGUISortMenuRendered(t, g, loop, "open 80x24 highlighted", 0)

	// The dialog is centered against the terminal and survives resize.
	setRealGUITerminalSize(t, 50, 16)
	waitRealGUI(t, g, loop, "resize 50x16", func() bool {
		width, height := g.Size()
		return width == 50 && height == 16
	})
	snap = realGUIUpdate(t, g, loop, "resize 50x16 snapshot", func() librarySortRealGISnapshot {
		return snapshotLibrarySortRealGUI(&r, g, counts)
	})
	if snap.currentView != LibrarySortPane || snap.menuSelected != library.BookOrderAuthor ||
		snap.query != "sort" || snap.order != library.BookOrderAuthor || !snap.resultsFocused {
		t.Fatalf("resize 50x16 changed menu state: %+v", snap)
	}
	assertRealGUISortMenuGeometry(t, "resize 50x16", snap)

	setRealGUITerminalSize(t, LibraryScreenMinWidth, LibraryScreenMinHeight)
	waitRealGUI(t, g, loop, "resize minimum", func() bool {
		width, height := g.Size()
		return width == LibraryScreenMinWidth && height == LibraryScreenMinHeight &&
			strings.Contains(realGUIFrameText(g, LibraryResultsView+"-frame"), "s Sort")
	})
	snap = realGUIUpdate(t, g, loop, "resize minimum snapshot", func() librarySortRealGISnapshot {
		return snapshotLibrarySortRealGUI(&r, g, counts)
	})
	if snap.currentView != LibrarySortPane || snap.menuSelected != library.BookOrderAuthor ||
		snap.query != "sort" || snap.order != library.BookOrderAuthor || !snap.resultsFocused {
		t.Fatalf("minimum resize changed menu state: %+v", snap)
	}
	assertRealGUISortMenuGeometry(t, "minimum menu", snap)
	waitRealGUISortMenuRendered(t, g, loop, "minimum menu highlighted", 0)
	if !strings.Contains(snap.resultsFrame, "s Sort") {
		t.Errorf("minimum focused book footer = %q, want s Sort hint", snap.resultsFrame)
	}

	setRealGUITerminalSize(t, 80, 24)
	waitRealGUI(t, g, loop, "resize back 80x24", func() bool {
		width, height := g.Size()
		return width == 80 && height == 24
	})
	snap = realGUIUpdate(t, g, loop, "resize back snapshot", func() librarySortRealGISnapshot {
		return snapshotLibrarySortRealGUI(&r, g, counts)
	})
	if snap.currentView != LibrarySortPane || snap.menuSelected != library.BookOrderAuthor ||
		snap.query != "sort" || snap.order != library.BookOrderAuthor || !snap.resultsFocused {
		t.Fatalf("resize back changed menu state: %+v", snap)
	}
	assertRealGUISortMenuGeometry(t, "resize back 80x24", snap)

	// Letters, Tab, space, and reader shortcuts must not leak under the modal.
	// Two Ups clamp at Author, then Down moves to Series.
	writeRealGUIInput(t, master, "osq?tl "+realGUISortTab+realGUISortUp+realGUISortUp+realGUISortDown, "modal shortcuts")
	waitRealGUI(t, g, loop, "modal shortcuts processed", func() bool {
		s := r.libraryScreen
		return s != nil && s.SortMenu != nil && s.SortMenu.Selected == library.BookOrderSeries
	})
	snap = realGUIUpdate(t, g, loop, "modal shortcuts snapshot", func() librarySortRealGISnapshot {
		return snapshotLibrarySortRealGUI(&r, g, counts)
	})
	if snap.query != "sort" || snap.order != library.BookOrderAuthor || !snap.resultsFocused ||
		snap.selection.Selected != 1 || !slices.Equal(snap.books, authorKeys) ||
		!snap.menuOpen || snap.menuSelected != library.BookOrderSeries ||
		snap.mode != LibrarySearchAll || snap.currentView != LibrarySortPane || snap.cursor ||
		snap.helpOpen || snap.themePicker || snap.libraryAdd || snap.narrationJob ||
		!snap.openerActive || snap.findCalls != 2 {
		t.Fatalf("modal shortcut keys leaked into underlying state: %+v", snap)
	}
	assertRealGUISortMenuGeometry(t, "modal shortcuts", snap)
	waitRealGUISortMenuRendered(t, g, loop, "modal shortcuts highlighted", 1)

	// Esc closes without applying or re-querying and restores focus.
	writeRealGUIInput(t, master, realGUISortEsc, "cancel sort menu")
	waitRealGUI(t, g, loop, "sort menu canceled", func() bool {
		s := r.libraryScreen
		return s != nil && s.SortMenu == nil
	})
	snap = realGUIUpdate(t, g, loop, "cancel snapshot", func() librarySortRealGISnapshot {
		return snapshotLibrarySortRealGUI(&r, g, counts)
	})
	if snap.query != "sort" || snap.order != library.BookOrderAuthor || !snap.resultsFocused ||
		snap.selection.Selected != 1 || !slices.Equal(snap.books, authorKeys) ||
		snap.menuOpen || snap.sortViewPresent || snap.sortFramePresent ||
		snap.currentView != LibrarySearchPane || snap.cursor || snap.pending || snap.findCalls != 2 ||
		snap.findOrders[library.BookOrderAuthor] != 2 || snap.findOrders[library.BookOrderSource] != 0 {
		t.Fatalf("Esc cancel changed state or requeried: %+v", snap)
	}

	// At minimum width, query focus advertises Down and the focused book list
	// advertises s; slash restores query focus without moving the selected row.
	setRealGUITerminalSize(t, LibraryScreenMinWidth, LibraryScreenMinHeight)
	waitRealGUI(t, g, loop, "minimum results state", func() bool {
		width, height := g.Size()
		return width == LibraryScreenMinWidth && height == LibraryScreenMinHeight &&
			strings.Contains(realGUIFrameText(g, LibraryResultsView+"-frame"), "s Sort")
	})
	writeRealGUIInput(t, master, "/", "focus query")
	waitRealGUI(t, g, loop, "query focus restored", func() bool {
		s := r.libraryScreen
		return s != nil && !s.ResultsFocused &&
			strings.Contains(realGUIFrameText(g, LibraryResultsView+"-frame"), "Down List")
	})
	snap = realGUIUpdate(t, g, loop, "query focus snapshot", func() librarySortRealGISnapshot {
		return snapshotLibrarySortRealGUI(&r, g, counts)
	})
	if snap.query != "sort" || snap.selection.Selected != 1 || snap.selectedKey != authorKeys[1] ||
		snap.currentView != LibrarySearchPane || !snap.cursor || snap.menuOpen || snap.pending ||
		snap.findCalls != 2 {
		t.Fatalf("slash focus restoration state = %+v, want query focus with selection preserved", snap)
	}
	if !strings.Contains(snap.resultsFrame, "Down List") {
		t.Errorf("minimum query footer = %q, want Down List hint", snap.resultsFrame)
	}
	writeRealGUIInput(t, master, realGUISortDown, "refocus results")
	waitRealGUI(t, g, loop, "results refocused", func() bool {
		s := r.libraryScreen
		return s != nil && s.ResultsFocused &&
			strings.Contains(realGUIFrameText(g, LibraryResultsView+"-frame"), "s Sort")
	})
	snap = realGUIUpdate(t, g, loop, "refocus snapshot", func() librarySortRealGISnapshot {
		return snapshotLibrarySortRealGUI(&r, g, counts)
	})
	if snap.selection.Selected != 1 || snap.selectedKey != authorKeys[1] || snap.cursor {
		t.Fatalf("Down refocus moved selection: %+v", snap)
	}

	setRealGUITerminalSize(t, 80, 24)
	waitRealGUI(t, g, loop, "restore 80x24", func() bool {
		width, height := g.Size()
		return width == 80 && height == 24
	})

	// A single write of s, Down, Enter proves the modal had actual focus
	// synchronously before the following keys dispatched, because all three
	// terminal events are drained before the next layout flush.
	writeRealGUIInput(t, master, "s"+realGUISortDown+realGUISortEnter, "synchronous menu keys")
	waitRealGUI(t, g, loop, "series order applied", func() bool {
		s := r.libraryScreen
		return s != nil && s.Order == library.BookOrderSeries && s.SortMenu == nil && !s.Pending &&
			len(s.Results.Books) == library.SearchResultLimit &&
			s.Results.Books[0].ID.Key == librarySortSeriesFirstKey()
	})
	snap = realGUIUpdate(t, g, loop, "series order snapshot", func() librarySortRealGISnapshot {
		return snapshotLibrarySortRealGUI(&r, g, counts)
	})
	if snap.query != "sort" || snap.order != library.BookOrderSeries || !snap.resultsFocused ||
		!slices.Equal(snap.books, seriesKeys) || snap.selection.Selected != 3 ||
		snap.selectedKey != exactKey(1) || snap.menuOpen ||
		snap.currentView != LibrarySearchPane || snap.cursor || snap.pending ||
		snap.findCalls != 3 || snap.findOrders[library.BookOrderAuthor] != 2 ||
		snap.findOrders[library.BookOrderSeries] != 1 ||
		snap.findScopes[library.BookScopeAll] != 3 {
		t.Fatalf("series sort state = %+v, want series order with preserved selected EntryID", snap)
	}
	assertRealGUISortNoSourceOrder(t, "series order", snap)

	// Reopen: menu starts on the applied order (Series), move to Title, commit.
	writeRealGUIInput(t, master, "s", "open menu for title")
	waitRealGUI(t, g, loop, "title menu open", func() bool {
		s := r.libraryScreen
		return s != nil && s.SortMenu != nil
	})
	snap = realGUIUpdate(t, g, loop, "title menu snapshot", func() librarySortRealGISnapshot {
		return snapshotLibrarySortRealGUI(&r, g, counts)
	})
	if snap.menuSelected != library.BookOrderSeries || snap.currentView != LibrarySortPane {
		t.Fatalf("reopened menu initial selection = %d focus=%q, want Series in sort view",
			snap.menuSelected, snap.currentView)
	}
	assertRealGUISortMenuGeometry(t, "reopened series menu", snap)
	writeRealGUIInput(t, master, realGUISortDown, "menu down to title")
	waitRealGUI(t, g, loop, "title highlighted", func() bool {
		s := r.libraryScreen
		return s != nil && s.SortMenu != nil && s.SortMenu.Selected == library.BookOrderTitle
	})
	waitRealGUISortMenuRendered(t, g, loop, "title highlighted rendered", 2)
	writeRealGUIInput(t, master, realGUISortEnter, "apply title")
	waitRealGUI(t, g, loop, "title order applied", func() bool {
		s := r.libraryScreen
		return s != nil && s.Order == library.BookOrderTitle && s.SortMenu == nil && !s.Pending &&
			len(s.Results.Books) == library.SearchResultLimit &&
			s.Results.Books[0].ID.Key == librarySortTitleFirstKey()
	})
	snap = realGUIUpdate(t, g, loop, "title order snapshot", func() librarySortRealGISnapshot {
		return snapshotLibrarySortRealGUI(&r, g, counts)
	})
	if snap.query != "sort" || snap.order != library.BookOrderTitle || !snap.resultsFocused ||
		!slices.Equal(snap.books, titleKeys) || snap.selection.Selected != 0 ||
		snap.selectedKey != librarySortTitleFirstKey() || snap.menuOpen ||
		snap.currentView != LibrarySearchPane || snap.cursor || snap.pending ||
		snap.findCalls != 4 || snap.findOrders[library.BookOrderTitle] != 1 {
		t.Fatalf("title sort state = %+v, want title order with fallback to first row", snap)
	}
	assertRealGUISortNoSourceOrder(t, "title order", snap)

	// Down clamps at the last option; Enter on the already-active option closes
	// without re-requesting results.
	writeRealGUIInput(t, master, "s", "open menu for active apply")
	waitRealGUI(t, g, loop, "active menu open", func() bool {
		s := r.libraryScreen
		return s != nil && s.SortMenu != nil
	})
	snap = realGUIUpdate(t, g, loop, "active menu snapshot", func() librarySortRealGISnapshot {
		return snapshotLibrarySortRealGUI(&r, g, counts)
	})
	if snap.menuSelected != library.BookOrderTitle || snap.currentView != LibrarySortPane {
		t.Fatalf("active menu selection = %d focus=%q, want Title in sort view", snap.menuSelected, snap.currentView)
	}
	assertRealGUISortMenuGeometry(t, "active title menu", snap)
	waitRealGUISortMenuRendered(t, g, loop, "active title menu rendered", 2)
	writeRealGUIInput(t, master, realGUISortDown+realGUISortEnter, "clamp bottom and apply active")
	waitRealGUI(t, g, loop, "active apply closed", func() bool {
		s := r.libraryScreen
		return s != nil && s.SortMenu == nil
	})
	snap = realGUIUpdate(t, g, loop, "active apply snapshot", func() librarySortRealGISnapshot {
		return snapshotLibrarySortRealGUI(&r, g, counts)
	})
	if snap.query != "sort" || snap.order != library.BookOrderTitle || !snap.resultsFocused ||
		!slices.Equal(snap.books, titleKeys) || snap.selection.Selected != 0 ||
		snap.selectedKey != librarySortTitleFirstKey() || snap.menuOpen || snap.pending ||
		snap.currentView != LibrarySearchPane || snap.cursor ||
		snap.findCalls != 4 || snap.findOrders[library.BookOrderTitle] != 1 {
		t.Fatalf("active apply changed state: %+v", snap)
	}

	// Invoke the production s handler from a real GUI update callback while
	// the book list has focus. No layout runs inside the callback, so actual
	// sort-view focus must already be set synchronously by the handler.
	shortcut := realGUIUpdate(t, g, loop, "synchronous sort shortcut", func() librarySortShortcutResult {
		s := r.libraryScreen
		snap := snapshotLibrarySortRealGUI(&r, g, counts)
		if s == nil || !s.ResultsFocused || s.SortMenu != nil {
			return librarySortShortcutResult{snapshot: snap,
				err: fmt.Errorf("precondition screen=%v focused=%t menu=%v", s != nil, snap.resultsFocused, snap.menuOpen)}
		}
		if err := terminalForTest(&r).librarySortShortcut(g); err != nil {
			return librarySortShortcutResult{snapshot: snap, err: err}
		}
		view := ""
		if current := g.CurrentView(); current != nil {
			view = current.Name()
		}
		snap = snapshotLibrarySortRealGUI(&r, g, counts)
		if s.SortMenu == nil || view != LibrarySortPane {
			return librarySortShortcutResult{snapshot: snap,
				err: fmt.Errorf("handler left menu=%+v current view=%q, want open menu focused on %s",
					s.SortMenu, view, LibrarySortPane)}
		}
		return librarySortShortcutResult{snapshot: snap}
	})
	if shortcut.err != nil {
		t.Fatalf("synchronous sort shortcut: %v", shortcut.err)
	}
	snap = shortcut.snapshot
	if snap.query != "sort" || snap.order != library.BookOrderTitle || !snap.resultsFocused ||
		!slices.Equal(snap.books, titleKeys) || snap.selection.Selected != 0 ||
		snap.selectedKey != librarySortTitleFirstKey() || !snap.menuOpen ||
		snap.menuSelected != library.BookOrderTitle || snap.currentView != LibrarySortPane ||
		snap.cursor || snap.pending || snap.findCalls != 4 {
		t.Fatalf("synchronous sort shortcut state = %+v, want Title menu focused without requery", snap)
	}
	assertRealGUISortMenuGeometry(t, "synchronous shortcut", snap)
	waitRealGUISortMenuRendered(t, g, loop, "synchronous shortcut rendered", 2)
	writeRealGUIInput(t, master, realGUISortEsc, "close synchronous menu")
	waitRealGUI(t, g, loop, "synchronous menu closed", func() bool {
		s := r.libraryScreen
		return s != nil && s.SortMenu == nil
	})
	snap = realGUIUpdate(t, g, loop, "synchronous menu cancel snapshot", func() librarySortRealGISnapshot {
		return snapshotLibrarySortRealGUI(&r, g, counts)
	})
	if snap.query != "sort" || snap.order != library.BookOrderTitle || !snap.resultsFocused ||
		!slices.Equal(snap.books, titleKeys) || snap.selection.Selected != 0 ||
		snap.menuOpen || snap.currentView != LibrarySearchPane || snap.cursor ||
		snap.findCalls != 4 {
		t.Fatalf("synchronous menu cancel changed state: %+v", snap)
	}

	// Top-level author search treats s as literal input when narration is
	// available. Enter opens a group using the active Title order; changing the
	// order inside the group re-requests the same exact name with the new order.
	writeRealGUIInput(t, master, realGUISortTab, "switch to authors")
	waitRealGUI(t, g, loop, "authors mode ready", func() bool {
		s := r.libraryScreen
		return s != nil && s.Mode == LibrarySearchAuthors && !s.Pending && len(s.Results.Names) > 0
	})
	snap = realGUIUpdate(t, g, loop, "authors mode snapshot", func() librarySortRealGISnapshot {
		return snapshotLibrarySortRealGUI(&r, g, counts)
	})
	if snap.query != "sort" || snap.mode != LibrarySearchAuthors || snap.order != library.BookOrderTitle ||
		snap.resultsFocused || snap.menuOpen ||
		snap.currentView != LibrarySearchPane || !snap.cursor || snap.narrationJob ||
		snap.findCalls != 4 {
		t.Fatalf("Tab switch to authors state = %+v, want query focus with Title order and no book search", snap)
	}
	if !strings.Contains(snap.resultsFrame, "[Authors] Limit: 500") {
		t.Errorf("authors results frame = %q, want [Authors] Limit: 500", snap.resultsFrame)
	}
	targetIndex := slices.Index(snap.names, "Sort Author 000")
	if targetIndex < 0 {
		t.Fatalf("author names = %v, want Sort Author 000", snap.names)
	}
	if targetIndex > 0 {
		sendRealGUIRepeatedKey(t, g, loop, master, realGUISortRepeatDown, targetIndex, "select Sort Author 000",
			func(done int) bool {
				s := r.libraryScreen
				return s != nil && s.Selection.Selected == done
			})
	}
	writeRealGUIInput(t, master, realGUISortEnter, "open author group")
	waitRealGUI(t, g, loop, "author group open", func() bool {
		s := r.libraryScreen
		return s != nil && s.Group != nil && s.Group.Name == "Sort Author 000" && !s.Pending &&
			s.Results.Err == nil && len(s.Results.Books) == 2 &&
			s.Results.Books[0].ID.Key == exactKey(0)
	})
	snap = realGUIUpdate(t, g, loop, "author group snapshot", func() librarySortRealGISnapshot {
		return snapshotLibrarySortRealGUI(&r, g, counts)
	})
	if snap.query != "" || snap.mode != LibrarySearchAll || snap.order != library.BookOrderTitle ||
		snap.resultsFocused || snap.groupName != "Sort Author 000" ||
		!slices.Equal(snap.books, []string{exactKey(0), exactKey(1)}) ||
		snap.currentView != LibrarySearchPane || !snap.cursor ||
		snap.findCalls != 5 || snap.findOrders[library.BookOrderTitle] != 2 ||
		snap.findScopes[library.BookScopeAuthor] != 1 ||
		snap.findScopes[library.BookScopeAll] != 4 {
		t.Fatalf("group open state = %+v, want author group sorted by active Title order with query focus", snap)
	}
	assertRealGUISortNoSourceOrder(t, "author group", snap)
	if !strings.Contains(snap.resultsFrame, "[Books: Sort Author 000] 2") {
		t.Errorf("group results frame = %q, want [Books: Sort Author 000] 2", snap.resultsFrame)
	}
	if strings.Contains(snap.resultsFrame, "Limit: 500") {
		t.Errorf("group results frame = %q, must not contain Limit: 500", snap.resultsFrame)
	}

	writeRealGUIInput(t, master, realGUISortDown, "focus group book list")
	waitRealGUI(t, g, loop, "group book list focused", func() bool {
		s := r.libraryScreen
		return s != nil && s.ResultsFocused && s.Selection.Selected == 0 && !g.Cursor
	})

	writeRealGUIInput(t, master, "s", "open group sort menu")
	waitRealGUI(t, g, loop, "group sort menu open", func() bool {
		s := r.libraryScreen
		return s != nil && s.SortMenu != nil
	})
	writeRealGUIInput(t, master, realGUISortUp, "move group sort to series")
	waitRealGUI(t, g, loop, "group series highlighted", func() bool {
		s := r.libraryScreen
		return s != nil && s.SortMenu != nil && s.SortMenu.Selected == library.BookOrderSeries
	})
	writeRealGUIInput(t, master, realGUISortEnter, "apply group series order")
	waitRealGUI(t, g, loop, "group series applied", func() bool {
		s := r.libraryScreen
		return s != nil && s.Group != nil && s.Group.Name == "Sort Author 000" &&
			s.Order == library.BookOrderSeries && s.SortMenu == nil && !s.Pending &&
			len(s.Results.Books) == 2 && s.Results.Books[0].ID.Key == exactKey(1)
	})
	snap = realGUIUpdate(t, g, loop, "group series snapshot", func() librarySortRealGISnapshot {
		return snapshotLibrarySortRealGUI(&r, g, counts)
	})
	if snap.query != "" || snap.mode != LibrarySearchAll || snap.order != library.BookOrderSeries ||
		!snap.resultsFocused || snap.groupName != "Sort Author 000" ||
		!slices.Equal(snap.books, []string{exactKey(1), exactKey(0)}) ||
		snap.selection.Selected != 1 || snap.selectedKey != exactKey(0) ||
		snap.findCalls != 6 || snap.findOrders[library.BookOrderSeries] != 2 ||
		snap.findOrders[library.BookOrderTitle] != 2 ||
		snap.findScopes[library.BookScopeAuthor] != 2 ||
		snap.findScopes[library.BookScopeAll] != 4 {
		t.Fatalf("group series state = %+v, want series order and preserved selected entry", snap)
	}
	assertRealGUISortNoSourceOrder(t, "group series", snap)

	writeRealGUIInput(t, master, realGUISortEsc, "leave group")
	waitRealGUI(t, g, loop, "group closed", func() bool {
		s := r.libraryScreen
		return s != nil && s.Group == nil && !s.Pending
	})
	snap = realGUIUpdate(t, g, loop, "group closed snapshot", func() librarySortRealGISnapshot {
		return snapshotLibrarySortRealGUI(&r, g, counts)
	})
	if snap.query != "sort" || snap.mode != LibrarySearchAuthors || snap.order != library.BookOrderTitle ||
		snap.resultsFocused || snap.groupName != "" || snap.currentView != LibrarySearchPane ||
		!snap.cursor || len(snap.books) != 0 || len(snap.names) == 0 || snap.findCalls != 6 {
		t.Fatalf("group Esc state = %+v, want restored names with saved parent Title order", snap)
	}

	writeRealGUIInput(t, master, "s", "literal s in authors")
	waitRealGUI(t, g, loop, "authors literal s", func() bool {
		s := r.libraryScreen
		return s != nil && s.Query == "sorts"
	})
	snap = realGUIUpdate(t, g, loop, "authors literal s snapshot", func() librarySortRealGISnapshot {
		return snapshotLibrarySortRealGUI(&r, g, counts)
	})
	if snap.query != "sorts" || snap.mode != LibrarySearchAuthors || snap.order != library.BookOrderTitle ||
		snap.resultsFocused || snap.menuOpen || snap.narrationJob || !snap.openerActive ||
		snap.findCalls != 6 {
		t.Fatalf("literal s in authors query = %q mode=%d state=%+v, want one literal s", snap.query, snap.mode, snap)
	}
	waitRealGUI(t, g, loop, "authors search settled", func() bool {
		s := r.libraryScreen
		return s != nil && !s.Pending
	})

	// Esc closes the library screen and removes both sort views; reader
	// shortcuts are active again once the library screen is gone.
	writeRealGUIInput(t, master, realGUISortEsc, "close library screen")
	waitRealGUI(t, g, loop, "library screen closed", func() bool {
		return r.libraryScreen == nil
	})
	snap = realGUIUpdate(t, g, loop, "closed library snapshot", func() librarySortRealGISnapshot {
		return snapshotLibrarySortRealGUI(&r, g, counts)
	})
	if snap.screenPresent || snap.menuOpen || snap.sortViewPresent || snap.sortFramePresent ||
		snap.currentView != OpenView || !snap.openerActive || snap.cursor {
		t.Fatalf("closed library state = %+v, want open dialog focus without sort views", snap)
	}

	// Reopening a fresh library screen resets the sort choice to Author.
	var reopenErr error
	realGUIUpdate(t, g, loop, "reopen library", func() bool {
		reopenErr = terminalForTest(&r).selectBook(g)
		return true
	})
	if reopenErr != nil {
		t.Fatalf("reopen library: %v", reopenErr)
	}
	waitRealGUI(t, g, loop, "reopened library indexed", func() bool {
		s := r.libraryScreen
		return s != nil && s.Loading == nil && s.IndexErr == nil && !s.Pending
	})
	snap = realGUIUpdate(t, g, loop, "reopened library snapshot", func() librarySortRealGISnapshot {
		return snapshotLibrarySortRealGUI(&r, g, counts)
	})
	if !snap.screenPresent || snap.query != "" || snap.mode != LibrarySearchAll ||
		snap.order != library.BookOrderAuthor || snap.resultsFocused || snap.menuOpen ||
		snap.currentView != LibrarySearchPane || !snap.cursor ||
		len(snap.books) != 0 || len(snap.names) != 0 ||
		snap.sortViewPresent || snap.sortFramePresent {
		t.Fatalf("reopened library state = %+v, want fresh Author-order query focus", snap)
	}
	if !strings.Contains(snap.searchFrame, "[All] [Authors] [Series] [Title]") ||
		!strings.Contains(snap.resultsFrame, "[Books]") {
		t.Fatalf("reopened frames = search %q results %q, want English tabs and [Books]",
			snap.searchFrame, snap.resultsFrame)
	}

	// Navigate beyond the former 25-row cutoff and verify the capped books list
	// still renders its count indicator and scrollbar.
	writeRealGUIInput(t, master, "sort", "reopened capped query")
	waitRealGUI(t, g, loop, "reopened capped results", func() bool {
		s := r.libraryScreen
		return s != nil && s.Query == "sort" && !s.Pending && s.Results.Err == nil &&
			len(s.Results.Books) == library.SearchResultLimit &&
			strings.Contains(realGUIFrameText(g, LibraryResultsView+"-frame"), cappedTitleCells) &&
			strings.Contains(realGUIFrameText(g, LibraryResultsView), "▓") &&
			strings.Contains(realGUIFrameText(g, LibraryResultsView), "░")
	})
	beforeScroll := realGUIUpdate(t, g, loop, "reopened scrollbar column", func() string {
		return libraryScrollbarColumn(realGUIFrameText(g, LibraryResultsView))
	})
	if beforeScroll == "" {
		t.Fatal("reopened capped results have no visible scrollbar column")
	}
	writeRealGUIInput(t, master, realGUISortDown, "focus reopened results")
	waitRealGUI(t, g, loop, "reopened results focused", func() bool {
		s := r.libraryScreen
		return s != nil && s.ResultsFocused && s.Selection.Selected == 0
	})
	sendRealGUIRepeatedKey(t, g, loop, master, realGUISortRepeatDown, 29, "navigate beyond former limit",
		func(done int) bool {
			s := r.libraryScreen
			return s != nil && s.ResultsFocused && s.Selection.Selected == done
		})
	waitRealGUI(t, g, loop, "results beyond former limit", func() bool {
		s := r.libraryScreen
		return s != nil && s.ResultsFocused && s.Selection.Selected == 29
	})
	snap = realGUIUpdate(t, g, loop, "beyond former limit snapshot", func() librarySortRealGISnapshot {
		return snapshotLibrarySortRealGUI(&r, g, counts)
	})
	if snap.selectedKey != authorKeys[29] || snap.selection.Selected != 29 {
		t.Fatalf("navigation beyond former limit selected = %q index=%d, want %q index 29",
			snap.selectedKey, snap.selection.Selected, authorKeys[29])
	}
	sendRealGUIRepeatedKey(t, g, loop, master, realGUISortRepeatDown, 80, "scroll deeper into capped results",
		func(done int) bool {
			s := r.libraryScreen
			return s != nil && s.Selection.Selected == 29+done
		})
	waitRealGUI(t, g, loop, "scrollbar thumb moved", func() bool {
		s := r.libraryScreen
		if s == nil || s.Selection.Selected != 109 {
			return false
		}
		column := libraryScrollbarColumn(realGUIFrameText(g, LibraryResultsView))
		return column != "" && column != beforeScroll
	})

	writeRealGUIInput(t, master, realGUISortEsc, "close reopened library screen")
	waitRealGUI(t, g, loop, "reopened library closed", func() bool {
		return r.libraryScreen == nil
	})
	writeRealGUIInput(t, master, "?", "reader help shortcut")
	waitRealGUI(t, g, loop, "reader help opened", func() bool {
		return r.HelpOpen
	})
	snap = realGUIUpdate(t, g, loop, "reader help snapshot", func() librarySortRealGISnapshot {
		return snapshotLibrarySortRealGUI(&r, g, counts)
	})
	if !snap.helpOpen || snap.screenPresent || snap.sortViewPresent || snap.sortFramePresent {
		t.Fatalf("underlying reader help shortcut = %+v, want help open after library closure", snap)
	}
}

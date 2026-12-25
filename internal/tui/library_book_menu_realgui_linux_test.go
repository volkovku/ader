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
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ader/internal/book"
	"ader/internal/library"
	"ader/internal/piper"

	"github.com/jroimartin/gocui"
	"github.com/nsf/termbox-go"
)

const libraryBookMenuRealGUIEnv = "ADER_TUI_LIBRARY_BOOK_MENU_REAL_GUI"

const (
	realGUIBookMenuUp         = "\x1bOA"
	realGUIBookMenuDown       = "\x1bOB"
	realGUIBookMenuEnter      = "\r"
	realGUIBookMenuEsc        = "\x1b"
	realGUIBookMenuTab        = "\t"
	realGUIBookMenuBacktab    = "\x1b[Z"
	realGUIBookMenuBarrierKey = "\x14"
)

func TestTC06_LibraryBookMenuRealGUI(t *testing.T) {
	if os.Getenv(libraryBookMenuRealGUIEnv) == "1" {
		testLibraryBookMenuRealGUI(t, '─')
		return
	}
	runRealGUITest(t, "TestTC06_LibraryBookMenuRealGUI", 80, 24,
		[]string{libraryBookMenuRealGUIEnv + "=1"}, true)
}

func TestLibraryBookMenuEastAsianRealGUI(t *testing.T) {
	if os.Getenv(libraryBookMenuRealGUIEnv) == "1" {
		testLibraryBookMenuRealGUI(t, '-')
		return
	}
	runRealGUITest(t, t.Name(), 12, 7,
		[]string{libraryBookMenuRealGUIEnv + "=1", "RUNEWIDTH_EASTASIAN=1"}, true)
}

type realGUIBookMenuCall struct {
	kind  string
	query string
	name  string
	scope library.BookScope
	order library.BookOrder
}

type realGUIBookMenuCounts struct {
	books   int
	groups  int
	authors int
	series  int
	opens   int
}

type realGUIBookMenuSource struct {
	mu    sync.Mutex
	calls []realGUIBookMenuCall
}

func (s *realGUIBookMenuSource) record(call realGUIBookMenuCall) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, call)
}

func (s *realGUIBookMenuSource) counts() realGUIBookMenuCounts {
	s.mu.Lock()
	defer s.mu.Unlock()
	var counts realGUIBookMenuCounts
	for _, call := range s.calls {
		switch call.kind {
		case "books":
			counts.books++
		case "groups":
			counts.groups++
		case "authors":
			counts.authors++
		case "series":
			counts.series++
		case "opens":
			counts.opens++
		}
	}
	return counts
}

func (s *realGUIBookMenuSource) last(kind string) (realGUIBookMenuCall, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.calls) - 1; i >= 0; i-- {
		if s.calls[i].kind == kind {
			return s.calls[i], true
		}
	}
	return realGUIBookMenuCall{}, false
}

func (s *realGUIBookMenuSource) groupBooks(scope library.BookScope, name string) []library.Entry {
	prefix := "author"
	metadata := book.Metadata{Title: "Wind Chaser", Authors: []string{name}}
	if scope == library.BookScopeSeries {
		prefix = "series"
		metadata = book.Metadata{Title: "Wind Chaser", Series: name}
	}
	calm := metadata
	calm.Title = "Calm Book"
	return []library.Entry{
		{ID: library.EntryID{Source: "stub", Key: prefix + "-wind.fb2"}, Metadata: metadata},
		{ID: library.EntryID{Source: "stub", Key: prefix + "-calm.fb2"}, Metadata: calm},
	}
}

func (s *realGUIBookMenuSource) stub() libraryScreenSourceStub {
	return libraryScreenSourceStub{
		findBooks: func(_ context.Context, text string, scope library.BookScope, order library.BookOrder) ([]library.Entry, int, error) {
			call := realGUIBookMenuCall{kind: "books", query: text, scope: scope, order: order}
			if scope == library.BookScopeAuthor || scope == library.BookScopeSeries {
				call.name = text
			}
			s.record(call)
			if scope != library.BookScopeAuthor && scope != library.BookScopeSeries {
				return nil, 0, nil
			}
			books := s.groupBooks(scope, text)
			return books, len(books), nil
		},
		findGroupBooks: func(_ context.Context, query, name string, scope library.BookScope, order library.BookOrder) ([]library.Entry, int, error) {
			s.record(realGUIBookMenuCall{kind: "groups", query: query, name: name, scope: scope, order: order})
			books := s.groupBooks(scope, name)
			if strings.EqualFold(strings.TrimSpace(query), "wind") {
				return books[:1], 1, nil
			}
			return books, len(books), nil
		},
		author: func(_ context.Context, query string) ([]string, error) {
			s.record(realGUIBookMenuCall{kind: "authors", query: query})
			return nil, nil
		},
		series: func(_ context.Context, query string) ([]string, error) {
			s.record(realGUIBookMenuCall{kind: "series", query: query})
			return nil, nil
		},
		open: func(context.Context, library.EntryID) (*book.Book, book.Location, error) {
			s.record(realGUIBookMenuCall{kind: "opens"})
			return nil, book.Location{}, errors.New("unexpected OpenWithLocation")
		},
	}
}

type realGUIBookMenuBarrier struct {
	count atomic.Int64
}

func newRealGUIBookMenuBarrier(t *testing.T, g *gocui.Gui) *realGUIBookMenuBarrier {
	t.Helper()
	barrier := &realGUIBookMenuBarrier{}
	if err := g.SetKeybinding("", gocui.KeyCtrlT, gocui.ModNone, func(*gocui.Gui, *gocui.View) error {
		barrier.count.Add(1)
		return nil
	}); err != nil {
		t.Fatalf("bind book-menu barrier key: %v", err)
	}
	return barrier
}

func (b *realGUIBookMenuBarrier) send(t *testing.T, g *gocui.Gui, loop *realGUILoop, master *os.File, input, label string) {
	t.Helper()
	want := b.count.Load() + 1
	writeRealGUIInput(t, master, input+realGUIBookMenuBarrierKey, label)
	waitRealGUI(t, g, loop, label, func() bool {
		return b.count.Load() == want
	})
}

type realGUIBookMenuSnapshot struct {
	screenPresent    bool
	query            string
	mode             LibrarySearchMode
	order            library.BookOrder
	resultsFocused   bool
	pending          bool
	selection        OpenList
	bookKeys         []string
	resultsTotal     int
	resultsErr       error
	openErr          error
	groupName        string
	groupScope       library.BookScope
	menuOpen         bool
	sortOpen         bool
	menuEntryID      library.EntryID
	menuSelected     int
	menuTop          int
	menuDestinations []LibraryBookDestination
	currentView      string
	cursor           bool
	width, height    int
	viewOrder        []string
	menuViewPresent  bool
	menuViewPos      [4]int
	menuFramePresent bool
	menuFramePos     [4]int
	menuFrameClip    bool
	menuViewEditable bool
	menuViewBuffer   string
	menuFrameBuffer  string
	searchFrame      string
	searchInput      string
	resultsFrame     string
	helpOpen         bool
	themePicker      bool
	openerActive     bool
	libraryAdd       bool
	narrationJob     bool
	spread           bool
}

func snapshotRealGUIBookMenu(r *AppPresenter, g *gocui.Gui) realGUIBookMenuSnapshot {
	snap := realGUIBookMenuSnapshot{
		cursor:       g.Cursor,
		helpOpen:     r.HelpOpen,
		themePicker:  r.themePicker != nil,
		openerActive: r.opener.Active,
		libraryAdd:   r.opener.LibraryAdd != nil,
		narrationJob: r.narration.Job != nil,
		spread:       r.Spread,
	}
	snap.width, snap.height = g.Size()
	if current := g.CurrentView(); current != nil {
		snap.currentView = current.Name()
	}
	for _, view := range g.Views() {
		snap.viewOrder = append(snap.viewOrder, view.Name())
	}
	snap.menuViewPos, snap.menuViewPresent = realGUIViewPosition(g, LibraryBookMenuPane)
	snap.menuFramePos, snap.menuFramePresent = realGUIViewPosition(g, LibraryBookMenuPane+"-frame")
	if view, err := g.View(LibraryBookMenuPane); err == nil {
		snap.menuViewEditable = view.Editable
	}
	if frame, err := g.View(LibraryBookMenuPane + "-frame"); err == nil {
		snap.menuFrameClip = frame.ClipWideUnderlay
	}
	snap.menuViewBuffer = realGUIFrameText(g, LibraryBookMenuPane)
	snap.menuFrameBuffer = realGUIFrameText(g, LibraryBookMenuPane+"-frame")
	snap.searchFrame = realGUIFrameText(g, LibrarySearchPane+"-frame")
	snap.searchInput = realGUIFrameText(g, LibrarySearchPane)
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
	snap.selection = screen.Selection
	snap.resultsTotal = screen.Results.Total
	snap.resultsErr = screen.Results.Err
	snap.openErr = screen.OpenErr
	snap.sortOpen = screen.SortMenu != nil
	snap.bookKeys = make([]string, len(screen.Results.Books))
	for index := range screen.Results.Books {
		snap.bookKeys[index] = screen.Results.Books[index].ID.Key
	}
	if screen.Group != nil {
		snap.groupName = screen.Group.Name
		snap.groupScope = screen.Group.Scope
	}
	if screen.BookMenu != nil {
		snap.menuOpen = true
		snap.menuEntryID = screen.BookMenu.EntryID
		snap.menuSelected = screen.BookMenu.Selection.Selected
		snap.menuTop = screen.BookMenu.Selection.Top
		snap.menuDestinations = slices.Clone(screen.BookMenu.Destinations)
	}
	return snap
}

type realGUIBookMenuRender struct {
	ok      bool
	columns int
	rows    []string
	reverse [][]string
}

func sampleRealGUIBookMenu(g *gocui.Gui) realGUIBookMenuRender {
	x0, y0, x1, y1, err := g.ViewPosition(LibraryBookMenuPane)
	if err != nil {
		return realGUIBookMenuRender{}
	}
	columns, rows := x1-x0-1, y1-y0-1
	if columns <= 0 || rows <= 0 {
		return realGUIBookMenuRender{}
	}
	render := realGUIBookMenuRender{ok: true, columns: columns}
	for row := 0; row < rows; row++ {
		sample := sampleRealGUIRow(g, LibraryBookMenuPane, row)
		if !sample.ok {
			return realGUIBookMenuRender{}
		}
		render.rows = append(render.rows, strings.TrimRight(realGUICellsText(sample.cells), " "))
		render.reverse = append(render.reverse, realGUIRowReverseRuns(sample.cells))
	}
	return render
}

func realGUIReverseContains(runs []string, text string) bool {
	for _, run := range runs {
		if strings.Contains(run, text) {
			return true
		}
	}
	return false
}

func realGUIBookMenuRowHighlighted(render realGUIBookMenuRender, row int, text string) bool {
	if row < 0 || row >= len(render.rows) || row >= len(render.reverse) {
		return false
	}
	return strings.TrimSpace(render.rows[row]) == text &&
		realGUIReverseContains(render.reverse[row], text)
}

func waitRealGUIBookMenuRender(t *testing.T, g *gocui.Gui, loop *realGUILoop, label string, rows int, ready func(realGUIBookMenuRender) bool) realGUIBookMenuRender {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var last realGUIBookMenuRender
	for {
		render := realGUIUpdate(t, g, loop, label, func() realGUIBookMenuRender {
			return sampleRealGUIBookMenu(g)
		})
		last = render
		if render.ok && len(render.rows) == rows && (ready == nil || ready(render)) {
			return render
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: timed out waiting for rendered menu: last = %+v", label, last)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func assertRealGUIBookMenuDividers(t *testing.T, g *gocui.Gui, loop *realGUILoop, r *AppPresenter, glyph rune, columns int, rows ...int) {
	t.Helper()
	realGUIUpdate(t, g, loop, "Book actions dividers", func() bool {
		x0, y0, x1, _, err := g.ViewPosition(LibraryBookMenuPane)
		if err != nil || x1-x0-1 != columns {
			t.Errorf("Book actions interior width = %d, err = %v, want %d", x1-x0-1, err, columns)
			return false
		}
		width, _ := termbox.Size()
		cells := termbox.CellBuffer()
		theme := r.activeTheme()
		want := termbox.Cell{Ch: glyph, Fg: termbox.Attribute(theme.FocusColor), Bg: termbox.Attribute(theme.FooterBackground)}
		for _, row := range rows {
			start := (y0+1+row)*width + x0 + 1
			for column, cell := range cells[start : start+columns] {
				if cell != want {
					t.Errorf("Book actions divider row %d column %d = %+v, want %+v", row, column, cell, want)
					break
				}
			}
		}
		return true
	})
}

func realGUIViewOrderIndex(order []string, name string) int {
	return slices.Index(order, name)
}

func assertRealGUIBookMenuGeometry(t *testing.T, label string, snap realGUIBookMenuSnapshot, destinations int) {
	t.Helper()
	if !snap.menuOpen || !snap.menuViewPresent || !snap.menuFramePresent {
		t.Fatalf("%s: menu view present=%t frame present=%t open=%t",
			label, snap.menuViewPresent, snap.menuFramePresent, snap.menuOpen)
	}
	width := min(48, snap.width)
	height := 5
	if destinations > 0 {
		height = min(snap.height, 6+destinations)
	}
	x, y := (snap.width-width)/2, (snap.height-height)/2
	wantView := [4]int{x, y, x + width - 1, y + height - 1}
	wantFrame := [4]int{x - 1, y - 1, x + width, y + height}
	if snap.menuViewPos != wantView {
		t.Errorf("%s: menu view position = %v, want %v for %dx%d with %d destinations",
			label, snap.menuViewPos, wantView, snap.width, snap.height, destinations)
	}
	if snap.menuFramePos != wantFrame {
		t.Errorf("%s: menu frame position = %v, want %v for %dx%d with %d destinations",
			label, snap.menuFramePos, wantFrame, snap.width, snap.height, destinations)
	}
	if !strings.Contains(snap.menuFrameBuffer, "[Book actions]") {
		t.Errorf("%s: menu frame = %q, want title [Book actions]", label, snap.menuFrameBuffer)
	}
	if !strings.Contains(snap.menuFrameBuffer, "Enter Select") ||
		!strings.Contains(snap.menuFrameBuffer, "Esc Cancel") {
		t.Errorf("%s: menu frame = %q, want Enter Select and Esc Cancel footer", label, snap.menuFrameBuffer)
	}
	if !snap.menuFrameClip {
		t.Errorf("%s: menu frame ClipWideUnderlay = false, want true", label)
	}
	if snap.menuViewEditable {
		t.Errorf("%s: menu view Editable = true, want read-only", label)
	}
	menuFrameIndex := realGUIViewOrderIndex(snap.viewOrder, LibraryBookMenuPane+"-frame")
	menuViewIndex := realGUIViewOrderIndex(snap.viewOrder, LibraryBookMenuPane)
	if menuFrameIndex < 0 || menuViewIndex < 0 {
		t.Fatalf("%s: menu views missing from order %q", label, snap.viewOrder)
	}
	for _, under := range []string{LibrarySearchPane, LibrarySearchPane + "-frame", LibraryResultsView, LibraryResultsView + "-frame"} {
		index := realGUIViewOrderIndex(snap.viewOrder, under)
		if index >= 0 && menuFrameIndex <= index {
			t.Errorf("%s: menu frame index %d not above %s index %d in %q",
				label, menuFrameIndex, under, index, snap.viewOrder)
		}
		if index >= 0 && menuViewIndex <= index {
			t.Errorf("%s: menu view index %d not above %s index %d in %q",
				label, menuViewIndex, under, index, snap.viewOrder)
		}
	}
}

type realGUIBookMenuFrameSample struct {
	top    realGUIRowSample
	bottom realGUIRowSample
}

func sampleRealGUIBookMenuFrame(g *gocui.Gui, menuHeight int) realGUIBookMenuFrameSample {
	return realGUIBookMenuFrameSample{
		top:    sampleRealGUIRow(g, LibraryBookMenuPane+"-frame", 0),
		bottom: sampleRealGUIRow(g, LibraryBookMenuPane+"-frame", menuHeight-1),
	}
}

func realGUIBookMenuFrameRendered(sample realGUIBookMenuFrameSample, menuWidth int) bool {
	if !sample.top.ok || len(sample.top.cells) != menuWidth ||
		!sample.bottom.ok || len(sample.bottom.cells) != menuWidth {
		return false
	}
	topText := realGUICellsText(sample.top.cells)
	if !strings.HasPrefix(topText, "╭[Book actions]") || !strings.HasSuffix(topText, "╮") {
		return false
	}
	bottomText := realGUICellsText(sample.bottom.cells)
	return strings.HasPrefix(bottomText, "╰") && strings.HasSuffix(bottomText, "╯") &&
		strings.Contains(bottomText, "Enter Select") && strings.Contains(bottomText, "Esc Cancel")
}

func assertRealGUIBookMenuFrameCorners(t *testing.T, g *gocui.Gui, loop *realGUILoop, label string, menuWidth, menuHeight int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var sample realGUIBookMenuFrameSample
	for {
		sample = realGUIUpdate(t, g, loop, label+" frame", func() realGUIBookMenuFrameSample {
			return sampleRealGUIBookMenuFrame(g, menuHeight)
		})
		if realGUIBookMenuFrameRendered(sample, menuWidth) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: timed out waiting for rendered menu frame: top=%q (%d cells, ok=%t) bottom=%q (%d cells, ok=%t)",
				label,
				realGUICellsText(sample.top.cells), len(sample.top.cells), sample.top.ok,
				realGUICellsText(sample.bottom.cells), len(sample.bottom.cells), sample.bottom.ok)
		}
		time.Sleep(2 * time.Millisecond)
	}
	top, bottom := sample.top, sample.bottom
	if !top.ok || len(top.cells) != menuWidth {
		t.Fatalf("%s: frame top cells = %d (ok=%t), want %d", label, len(top.cells), top.ok, menuWidth)
	}
	topText := realGUICellsText(top.cells)
	if !strings.HasPrefix(topText, "╭[Book actions]") || !strings.HasSuffix(topText, "╮") {
		t.Errorf("%s: frame top = %q, want intact corners and [Book actions]", label, topText)
	}
	if !bottom.ok || len(bottom.cells) != menuWidth {
		t.Fatalf("%s: frame bottom cells = %d (ok=%t), want %d", label, len(bottom.cells), bottom.ok, menuWidth)
	}
	bottomText := realGUICellsText(bottom.cells)
	if !strings.HasPrefix(bottomText, "╰") || !strings.HasSuffix(bottomText, "╯") ||
		!strings.Contains(bottomText, "Enter Select") || !strings.Contains(bottomText, "Esc Cancel") {
		t.Errorf("%s: frame bottom = %q, want intact footer", label, bottomText)
	}
}

func waitRealGUIBookMenuOpen(t *testing.T, r *AppPresenter, g *gocui.Gui, loop *realGUILoop, label string) {
	t.Helper()
	waitRealGUI(t, g, loop, label, func() bool {
		screen := r.libraryScreen
		if screen == nil || screen.BookMenu == nil || g.Cursor {
			return false
		}
		current := g.CurrentView()
		if current == nil || current.Name() != LibraryBookMenuPane {
			return false
		}
		if _, err := g.View(LibraryBookMenuPane); err != nil {
			return false
		}
		if _, err := g.View(LibraryBookMenuPane + "-frame"); err != nil {
			return false
		}
		return true
	})
}

func testLibraryBookMenuRealGUI(t *testing.T, glyph rune) {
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

	const (
		initialQuery = "menu"
		seriesName   = "Series Cycle"
	)
	coauthorName := "Coauthor 漢字 Very Long Name That Must Clip In Menu"
	menuEntry := library.Entry{
		ID: library.EntryID{Source: "stub", Key: "menu-book.fb2"},
		Metadata: book.Metadata{
			Title: "Menu Book",
			Authors: []string{
				"One Author",
				"Two Author",
				"Three Author",
				"Four Author",
				"Five Author",
				"  Coauthor   漢字 Very Long Name That Must Clip In Menu  ",
			},
			Series: "  " + seriesName + "  ",
		},
	}
	plainEntry := library.Entry{
		ID:       library.EntryID{Source: "stub", Key: "plain-book.fb2"},
		Metadata: book.Metadata{Title: "Plain Book"},
	}
	books := []library.Entry{menuEntry, plainEntry}
	wantDestinations := []LibraryBookDestination{
		{Name: "One Author", Scope: library.BookScopeAuthor},
		{Name: "Two Author", Scope: library.BookScopeAuthor},
		{Name: "Three Author", Scope: library.BookScopeAuthor},
		{Name: "Four Author", Scope: library.BookScopeAuthor},
		{Name: "Five Author", Scope: library.BookScopeAuthor},
		{Name: coauthorName, Scope: library.BookScopeAuthor},
		{Name: seriesName, Scope: library.BookScopeSeries},
	}
	source := &realGUIBookMenuSource{}
	entry := library.RegistryEntry{Name: "Библиотека", Path: "/library"}
	screen := &LibrarySearchPresenter{
		Source: source.stub(),
		Entry:  entry,
		Mode:   LibrarySearchTitles,
		Query:  initialQuery,
		Order:  library.BookOrderSeries,
		Results: LibrarySearchResult{
			Books: books,
			Total: len(books),
		},
		Selection:      OpenList{Selected: 0, Top: 0},
		ResultsFocused: true,
	}
	g, err := gocui.NewGui(gocui.Output256)
	if err != nil {
		t.Fatalf("gocui.NewGui: %v", err)
	}
	r := AppPresenter{
		themeIndex: ThemeIndexForID(DefaultThemeID),
		narration:  narration{Engine: piper.Engine{Model: "test"}},
	}
	r.enterLibraryScreen(screen)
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
		t.Fatal("narration engine must be available for wildcard reader shortcuts")
	}
	if err := terminalForTest(&r).bindKeys(g); err != nil {
		t.Fatalf("bindKeys: %v", err)
	}
	barrier := newRealGUIBookMenuBarrier(t, g)
	loop = startRealGUILoop(g)
	waitRealGUI(t, g, loop, "initial book result screen", func() bool {
		s := r.libraryScreen
		if s == nil || s.Loading != nil || s.Pending || !s.ResultsFocused {
			return false
		}
		if current := g.CurrentView(); current == nil || current.Name() != LibrarySearchPane {
			return false
		}
		_, resultsErr := g.View(LibraryResultsView)
		return resultsErr == nil && !g.Cursor
	})
	initialSnap := realGUIUpdate(t, g, loop, "initial snapshot", func() realGUIBookMenuSnapshot {
		return snapshotRealGUIBookMenu(&r, g)
	})
	if !initialSnap.screenPresent || initialSnap.query != initialQuery ||
		initialSnap.mode != LibrarySearchTitles || initialSnap.order != library.BookOrderSeries ||
		!initialSnap.resultsFocused || initialSnap.selection != (OpenList{Selected: 0, Top: 0}) ||
		!slices.Equal(initialSnap.bookKeys, []string{menuEntry.ID.Key, plainEntry.ID.Key}) ||
		initialSnap.menuOpen || initialSnap.sortOpen || initialSnap.currentView != LibrarySearchPane || initialSnap.cursor {
		t.Fatalf("initial screen = %+v, want focused originating Title list", initialSnap)
	}
	initialSpread := initialSnap.spread

	// Open the modeless-owner book menu from the selected result and observe
	// modal layering, geometry, divider, hidden cursor and highlighted Open book.
	writeRealGUIInput(t, master, realGUIBookMenuEnter, "open book action menu")
	waitRealGUIBookMenuOpen(t, &r, g, loop, "book action menu open")
	menuSnap := realGUIUpdate(t, g, loop, "menu opened snapshot", func() realGUIBookMenuSnapshot {
		return snapshotRealGUIBookMenu(&r, g)
	})
	if !menuSnap.menuOpen || menuSnap.menuEntryID != menuEntry.ID ||
		menuSnap.menuSelected != 0 || menuSnap.menuTop != 0 ||
		!slices.Equal(menuSnap.menuDestinations, wantDestinations) {
		t.Fatalf("opened menu = %+v, want Open book selected for %v with destinations %+v",
			menuSnap, menuEntry.ID, wantDestinations)
	}
	if menuSnap.currentView != LibraryBookMenuPane || menuSnap.cursor {
		t.Fatalf("opened menu focus=%q cursor=%t, want own hidden-cursor view",
			menuSnap.currentView, menuSnap.cursor)
	}
	if glyph == '-' {
		waitRealGUIBookMenuRender(t, g, loop, "East Asian Book actions", 5, func(render realGUIBookMenuRender) bool {
			return realGUIBookMenuRowHighlighted(render, 0, "Open book")
		})
		assertRealGUIBookMenuDividers(t, g, loop, &r, glyph, 10, 1, 3)
		return
	}
	assertRealGUIBookMenuGeometry(t, "opened menu", menuSnap, len(wantDestinations))
	assertRealGUIBookMenuFrameCorners(t, g, loop, "opened menu", 48, 13)
	render := waitRealGUIBookMenuRender(t, g, loop, "opened menu render", 11, func(render realGUIBookMenuRender) bool {
		return realGUIBookMenuRowHighlighted(render, 0, "Open book")
	})
	if !render.ok || len(render.rows) != 11 {
		t.Fatalf("menu render = %+v, want 11 rows", render)
	}
	if got := strings.TrimSpace(render.rows[0]); got != "Open book" {
		t.Errorf("menu first row = %q, want Open book", got)
	}
	if !realGUIReverseContains(render.reverse[0], "Open book") {
		t.Errorf("Open book highlight runs = %q, want highlighted Open book", render.reverse[0])
	}
	assertRealGUIBookMenuDividers(t, g, loop, &r, glyph, 46, 1, 3)
	if strings.TrimSpace(render.rows[2]) != "Export" {
		t.Fatalf("menu export row = %q, want Export", render.rows[2])
	}
	for destinationIndex, destination := range wantDestinations {
		row := 4 + destinationIndex
		text := strings.TrimSpace(render.rows[row])
		if destinationIndex == 5 {
			if !strings.HasPrefix(text, "Go to Coauthor 漢字") || !strings.Contains(text, "…") ||
				strings.Contains(text, coauthorName) || len([]rune(text)) > render.columns {
				t.Errorf("wide clipped destination row = %q, want clipped %q with ellipsis within %d columns",
					text, coauthorName, render.columns)
			}
			continue
		}
		wantText := "Go to " + destination.Name
		if text != wantText {
			t.Errorf("destination row %d = %q, want %q", row, text, wantText)
		}
	}
	if got := source.counts(); got != (realGUIBookMenuCounts{}) {
		t.Fatalf("opening menu called source: %+v", got)
	}

	checkWrap := func(key, label string, selected, top int, arrow string) {
		t.Helper()
		barrier.send(t, g, loop, master, key, label)
		snap := realGUIUpdate(t, g, loop, label+" snapshot", func() realGUIBookMenuSnapshot {
			return snapshotRealGUIBookMenu(&r, g)
		})
		footer, hasCorner := strings.CutSuffix(snap.menuFrameBuffer, "╯")
		indicators := strings.TrimPrefix(footer, strings.TrimRight(footer, "↑↓^v"))
		if !snap.menuOpen || snap.currentView != LibraryBookMenuPane ||
			snap.menuSelected != selected || snap.menuTop != top || !hasCorner || indicators != arrow {
			t.Fatalf("%s: selected=%d top=%d focus=%q frame=%q, want selected=%d top=%d menu focus and %q",
				label, snap.menuSelected, snap.menuTop, snap.currentView, snap.menuFrameBuffer, selected, top, arrow)
		}
	}

	checkWrap(realGUIBookMenuUp, "Up from Open book", 8, 0, "")
	checkWrap(realGUIBookMenuDown, "Down from the last destination", 0, 0, "")

	// Walk to the long wide coauthor destination and inspect its clipped row.
	for want := 1; want <= 7; want++ {
		writeRealGUIInput(t, master, realGUIBookMenuDown, fmt.Sprintf("menu down to %d", want))
		selected := want
		waitRealGUI(t, g, loop, fmt.Sprintf("menu selected %d", selected), func() bool {
			s := r.libraryScreen
			return s != nil && s.BookMenu != nil && s.BookMenu.Selection.Selected == selected
		})
	}
	longSnap := realGUIUpdate(t, g, loop, "long destination snapshot", func() realGUIBookMenuSnapshot {
		return snapshotRealGUIBookMenu(&r, g)
	})
	if longSnap.menuSelected != 7 || longSnap.menuTop != 0 {
		t.Fatalf("long destination selection = selected %d top %d, want selected 7 top 0",
			longSnap.menuSelected, longSnap.menuTop)
	}
	longRender := waitRealGUIBookMenuRender(t, g, loop, "long destination render", 11, func(render realGUIBookMenuRender) bool {
		row := 4 + 5
		return row < len(render.reverse) && realGUIReverseContains(render.reverse[row], "Go to")
	})
	if !longRender.ok || len(longRender.rows) != 11 {
		t.Fatalf("long destination render = %+v, want 11 rows", longRender)
	}
	longRow := strings.TrimSpace(longRender.rows[4+5])
	if !strings.HasPrefix(longRow, "Go to Coauthor 漢字") || !strings.Contains(longRow, "…") ||
		strings.Contains(longRow, coauthorName) || !realGUIReverseContains(longRender.reverse[4+5], "Go to") {
		t.Errorf("highlighted long destination row = %q runs=%q, want clipped selected Go to row",
			longRow, longRender.reverse[4+5])
	}
	assertRealGUIBookMenuFrameCorners(t, g, loop, "long destination clipped", 48, 13)

	// Down reaches the last destination.
	writeRealGUIInput(t, master, realGUIBookMenuDown, "menu down to last")
	waitRealGUI(t, g, loop, "menu selected last", func() bool {
		s := r.libraryScreen
		return s != nil && s.BookMenu != nil && s.BookMenu.Selection.Selected == len(wantDestinations)+1
	})
	lastSnap := realGUIUpdate(t, g, loop, "last destination snapshot", func() realGUIBookMenuSnapshot {
		return snapshotRealGUIBookMenu(&r, g)
	})
	if lastSnap.menuSelected != len(wantDestinations)+1 || lastSnap.menuTop != 0 {
		t.Fatalf("last destination selected=%d top=%d, want %d and 0",
			lastSnap.menuSelected, lastSnap.menuTop, len(wantDestinations)+1)
	}
	lastRender := waitRealGUIBookMenuRender(t, g, loop, "last destination render", 11, func(render realGUIBookMenuRender) bool {
		return realGUIBookMenuRowHighlighted(render, 4+6, "Go to "+seriesName)
	})
	if got := strings.TrimSpace(lastRender.rows[4+6]); got != "Go to "+seriesName ||
		!realGUIReverseContains(lastRender.reverse[4+6], "Go to "+seriesName) {
		t.Errorf("last destination row = %q runs=%q, want highlighted %q",
			got, lastRender.reverse[4+6], "Go to "+seriesName)
	}

	// Shrinking preserves Open book above the divider while scrolling the
	// destination origin and clipping the long wide name.
	setRealGUITerminalSize(t, 80, 10)
	waitRealGUI(t, g, loop, "small menu scrolled origin", func() bool {
		if w, h := g.Size(); w != 80 || h != 10 {
			return false
		}
		s := r.libraryScreen
		if s == nil || s.BookMenu == nil || s.BookMenu.Selection.Top != 3 {
			return false
		}
		x0, y0, x1, y1, err := g.ViewPosition(LibraryBookMenuPane)
		if err != nil {
			return false
		}
		return x0 == 16 && y0 == 0 && x1 == 63 && y1 == 9
	})
	smallSnap := realGUIUpdate(t, g, loop, "small menu snapshot", func() realGUIBookMenuSnapshot {
		return snapshotRealGUIBookMenu(&r, g)
	})
	if !strings.HasSuffix(smallSnap.menuFrameBuffer, "↑╯") {
		t.Fatalf("scrolled menu frame = %q, want up arrow", smallSnap.menuFrameBuffer)
	}
	if smallSnap.menuSelected != len(wantDestinations)+1 || smallSnap.menuTop != 3 {
		t.Fatalf("small menu selection = selected %d top %d, want selected %d top 3",
			smallSnap.menuSelected, smallSnap.menuTop, len(wantDestinations)+1)
	}
	assertRealGUIBookMenuGeometry(t, "small scrolled menu", smallSnap, len(wantDestinations))
	assertRealGUIBookMenuFrameCorners(t, g, loop, "small scrolled menu", 48, 10)
	smallRender := waitRealGUIBookMenuRender(t, g, loop, "small menu render", 8, func(render realGUIBookMenuRender) bool {
		return realGUIBookMenuRowHighlighted(render, 7, "Go to "+seriesName)
	})
	if !smallRender.ok || len(smallRender.rows) != 8 {
		t.Fatalf("small menu render = %+v, want 8 rows", smallRender)
	}
	if got := strings.TrimSpace(smallRender.rows[0]); got != "Open book" {
		t.Errorf("scrolled menu Open book row = %q, want always visible", got)
	}
	assertRealGUIBookMenuDividers(t, g, loop, &r, glyph, 46, 1, 3)
	if got := strings.TrimSpace(smallRender.rows[4]); got != "Go to Four Author" {
		t.Errorf("scrolled first destination row = %q, want fourth metadata destination", got)
	}
	if got := strings.TrimSpace(smallRender.rows[7]); got != "Go to "+seriesName ||
		!realGUIReverseContains(smallRender.reverse[7], "Go to "+seriesName) {
		t.Errorf("scrolled selected row = %q runs=%q, want highlighted %q",
			got, smallRender.reverse[7], "Go to "+seriesName)
	}
	checkWrap(realGUIBookMenuDown, "Down wraps to Open book", 0, 0, "↓")
	checkWrap(realGUIBookMenuUp, "Up wraps to the last destination", 8, 3, "↑")

	setRealGUITerminalSize(t, 12, 7)
	waitRealGUI(t, g, loop, "minimum Book actions viewport", func() bool {
		w, h := g.Size()
		return w == 12 && h == 7 && r.libraryScreen != nil && r.libraryScreen.BookMenu != nil &&
			r.libraryScreen.BookMenu.Selection.Top == 6
	})
	frame := realGUIUpdate(t, g, loop, "minimum Book actions frame", func() realGUIBookMenuFrameSample {
		return sampleRealGUIBookMenuFrame(g, 7)
	})
	if !frame.top.ok || !frame.bottom.ok || realGUICellsText(frame.top.cells) != "╭[Book acti╮" ||
		realGUICellsText(frame.bottom.cells) != "╰Enter Esc↑╯" {
		t.Errorf("minimum Book actions frame top=%q bottom=%q", realGUICellsText(frame.top.cells), realGUICellsText(frame.bottom.cells))
	}
	checkWrap(realGUIBookMenuDown, "minimum Down wraps", 0, 0, "↓")
	compact := waitRealGUIBookMenuRender(t, g, loop, "minimum Book actions rows", 5, func(render realGUIBookMenuRender) bool {
		return realGUIBookMenuRowHighlighted(render, 0, "Open book")
	})
	wantCompact := []string{" Open book", "──────────", " Export", "──────────", " Go to On…"}
	if compact.columns != 10 || !slices.Equal(compact.rows, wantCompact) {
		t.Errorf("minimum Book actions rows = %q, want fixed actions, two dividers and one destination", compact.rows)
	}
	checkCompact := func(label string, row int, selected, footer string) {
		t.Helper()
		waitRealGUIBookMenuRender(t, g, loop, label, 5, func(render realGUIBookMenuRender) bool {
			return realGUIBookMenuRowHighlighted(render, row, selected)
		})
		assertRealGUIBookMenuDividers(t, g, loop, &r, glyph, 10, 1, 3)
		realGUIUpdate(t, g, loop, label+" frame", func() bool {
			cells := termbox.CellBuffer()
			for y := 1; y <= 5; y++ {
				if left, right := cells[y*12].Ch, cells[y*12+11].Ch; left != '│' || right != '│' {
					t.Errorf("%s: row %d borders = %q and %q, want │ on both sides", label, y, left, right)
				}
			}
			bottom := sampleRealGUIBookMenuFrame(g, 7).bottom
			if got := realGUICellsText(bottom.cells); got != footer {
				t.Errorf("%s: footer = %q, want %q", label, got, footer)
			}
			return true
		})
	}
	checkCompact("minimum Open book", 0, "Open book", "╰Enter Esc↓╯")
	checkWrap(realGUIBookMenuDown, "minimum Export", 1, 0, "↓")
	checkCompact("minimum Export", 2, "Export", "╰Enter Esc↓╯")
	checkWrap(realGUIBookMenuDown, "minimum first destination", 2, 0, "↓")
	checkCompact("minimum first destination", 4, "Go to On…", "╰Enter Esc↓╯")
	checkWrap(realGUIBookMenuDown, "minimum second destination", 3, 1, "↑↓")
	checkCompact("minimum second destination", 4, "Go to Tw…", "╰Enter Es↑↓╯")
	checkWrap(realGUIBookMenuUp, "minimum back to first destination", 2, 0, "↓")
	checkWrap(realGUIBookMenuUp, "minimum back to Export", 1, 0, "↓")
	checkWrap(realGUIBookMenuUp, "minimum back to Open book", 0, 0, "↓")
	checkWrap(realGUIBookMenuUp, "minimum Up wraps", 8, 6, "↑")
	checkCompact("minimum last destination", 4, "Go to Se…", "╰Enter Esc↑╯")

	// Restoring height clamps the destination origin back to zero.
	setRealGUITerminalSize(t, 80, 24)
	waitRealGUI(t, g, loop, "restored menu origin", func() bool {
		if w, h := g.Size(); w != 80 || h != 24 {
			return false
		}
		s := r.libraryScreen
		return s != nil && s.BookMenu != nil && s.BookMenu.Selection.Top == 0 &&
			s.BookMenu.Selection.Selected == len(wantDestinations)+1
	})
	restoredRender := waitRealGUIBookMenuRender(t, g, loop, "restored menu render", 11, func(render realGUIBookMenuRender) bool {
		return realGUIBookMenuRowHighlighted(render, 10, "Go to "+seriesName)
	})
	if !restoredRender.ok || len(restoredRender.rows) != 11 {
		t.Fatalf("restored menu render = %+v, want 11 rows", restoredRender)
	}
	if got := strings.TrimSpace(restoredRender.rows[4]); got != "Go to One Author" {
		t.Errorf("restored first destination row = %q, want origin reset to first", got)
	}
	if got := strings.TrimSpace(restoredRender.rows[10]); got != "Go to "+seriesName ||
		!realGUIReverseContains(restoredRender.reverse[10], "Go to "+seriesName) {
		t.Errorf("restored selected row = %q runs=%q, want highlighted %q",
			got, restoredRender.reverse[10], "Go to "+seriesName)
	}

	// Typing, shortcuts, sort/search shortcuts and tabs must not reach the
	// library or reader while the action menu owns focus.
	beforeBlocked := realGUIUpdate(t, g, loop, "before blocked keys snapshot", func() realGUIBookMenuSnapshot {
		return snapshotRealGUIBookMenu(&r, g)
	})
	barrier.send(t, g, loop, master,
		"q?lto/s a"+realGUIBookMenuTab+realGUIBookMenuBacktab,
		"menu suppresses reader and library keys")
	afterBlocked := realGUIUpdate(t, g, loop, "after blocked keys snapshot", func() realGUIBookMenuSnapshot {
		return snapshotRealGUIBookMenu(&r, g)
	})
	if !afterBlocked.menuOpen || afterBlocked.sortOpen || afterBlocked.currentView != LibraryBookMenuPane || afterBlocked.cursor ||
		afterBlocked.menuSelected != beforeBlocked.menuSelected ||
		afterBlocked.menuTop != beforeBlocked.menuTop || afterBlocked.query != initialQuery ||
		afterBlocked.mode != LibrarySearchTitles || afterBlocked.order != library.BookOrderSeries ||
		!slices.Equal(afterBlocked.bookKeys, initialSnap.bookKeys) ||
		afterBlocked.selection != initialSnap.selection || !afterBlocked.resultsFocused ||
		afterBlocked.helpOpen || afterBlocked.themePicker || afterBlocked.openerActive ||
		afterBlocked.libraryAdd || afterBlocked.narrationJob || afterBlocked.spread != initialSpread {
		t.Fatalf("blocked keys leaked through menu: before=%+v after=%+v", beforeBlocked, afterBlocked)
	}
	if got := source.counts(); got != (realGUIBookMenuCounts{}) {
		t.Fatalf("blocked keys made source calls: %+v", got)
	}

	// Esc dismisses only the menu and restores the originating Title list.
	writeRealGUIInput(t, master, realGUIBookMenuEsc, "dismiss book menu")
	waitRealGUI(t, g, loop, "book menu dismissed", func() bool {
		s := r.libraryScreen
		if s == nil || s.BookMenu != nil || s.Group != nil {
			return false
		}
		if current := g.CurrentView(); current == nil || current.Name() != LibrarySearchPane {
			return false
		}
		if g.Cursor {
			return false
		}
		if _, err := g.View(LibraryBookMenuPane); err != gocui.ErrUnknownView {
			return false
		}
		if _, err := g.View(LibraryBookMenuPane + "-frame"); err != gocui.ErrUnknownView {
			return false
		}
		return true
	})
	dismissedSnap := realGUIUpdate(t, g, loop, "dismissed snapshot", func() realGUIBookMenuSnapshot {
		return snapshotRealGUIBookMenu(&r, g)
	})
	if !dismissedSnap.screenPresent || dismissedSnap.menuOpen || dismissedSnap.sortOpen ||
		dismissedSnap.menuViewPresent || dismissedSnap.menuFramePresent ||
		dismissedSnap.query != initialQuery || dismissedSnap.mode != LibrarySearchTitles ||
		dismissedSnap.order != library.BookOrderSeries || !dismissedSnap.resultsFocused ||
		dismissedSnap.selection != initialSnap.selection ||
		!slices.Equal(dismissedSnap.bookKeys, initialSnap.bookKeys) ||
		dismissedSnap.currentView != LibrarySearchPane || dismissedSnap.cursor {
		t.Fatalf("Esc dismissal changed originating list: %+v", dismissedSnap)
	}
	requireRealGUIAllTabs(t, g, loop, "Esc restored Title tabs", "Title")
	if !strings.Contains(dismissedSnap.searchInput, " Search:") ||
		!strings.Contains(dismissedSnap.searchInput, initialQuery) {
		t.Errorf("restored search input = %q, want original query %q", dismissedSnap.searchInput, initialQuery)
	}
	if got := source.counts(); got != (realGUIBookMenuCounts{}) {
		t.Fatalf("Esc dismissal made source calls: %+v", got)
	}

	runTrip := func(
		t *testing.T,
		label, destName string,
		scope library.BookScope,
		destSelected int,
		prefix string,
		wide, expectLibrary bool,
		groupKeyPrefix string,
	) {
		t.Helper()
		beforeTrip := source.counts()
		writeRealGUIInput(t, master, realGUIBookMenuEnter, label+" open menu")
		waitRealGUIBookMenuOpen(t, &r, g, loop, label+" menu open")
		for want := 1; want <= destSelected; want++ {
			writeRealGUIInput(t, master, realGUIBookMenuDown, fmt.Sprintf("%s menu down %d", label, want))
			selected := want
			waitRealGUI(t, g, loop, fmt.Sprintf("%s menu selected %d", label, selected), func() bool {
				s := r.libraryScreen
				return s != nil && s.BookMenu != nil && s.BookMenu.Selection.Selected == selected
			})
		}
		writeRealGUIInput(t, master, realGUIBookMenuEnter, label+" activate destination")
		waitRealGUI(t, g, loop, label+" group open", func() bool {
			s := r.libraryScreen
			if s == nil || s.Group == nil || s.BookMenu != nil || s.Pending || s.Results.Err != nil {
				return false
			}
			if s.Group.Name != destName || s.Group.Scope != scope ||
				s.Mode != LibrarySearchAll || s.Query != "" || s.ResultsFocused ||
				s.Order != library.BookOrderSeries || len(s.Results.Books) != 2 ||
				s.Results.Books[0].ID.Key != groupKeyPrefix+"-wind.fb2" ||
				s.Results.Books[1].ID.Key != groupKeyPrefix+"-calm.fb2" {
				return false
			}
			if !g.Cursor {
				return false
			}
			current := g.CurrentView()
			return current != nil && current.Name() == LibrarySearchPane
		})
		groupSnap := realGUIUpdate(t, g, loop, label+" group snapshot", func() realGUIBookMenuSnapshot {
			cells := termbox.CellBuffer()
			if cells[3*80+10].Fg != termbox.Attribute(r.activeTheme().FocusColor) ||
				cells[6*80+10].Fg != termbox.Attribute(r.activeTheme().FocusColor) ||
				cells[0].Fg == termbox.Attribute(r.activeTheme().PageBorder) {
				t.Error("group should retain both catalog accents and dim the reader")
			}
			return snapshotRealGUIBookMenu(&r, g)
		})
		if !groupSnap.screenPresent || groupSnap.menuOpen || groupSnap.sortOpen ||
			groupSnap.menuViewPresent || groupSnap.menuFramePresent ||
			groupSnap.groupName != destName || groupSnap.groupScope != scope ||
			groupSnap.mode != LibrarySearchAll || groupSnap.query != "" ||
			groupSnap.resultsFocused || groupSnap.currentView != LibrarySearchPane ||
			!groupSnap.cursor || groupSnap.order != library.BookOrderSeries ||
			!slices.Equal(groupSnap.bookKeys, []string{
				groupKeyPrefix + "-wind.fb2", groupKeyPrefix + "-calm.fb2",
			}) {
			t.Fatalf("%s group snapshot = %+v, want single focused group with empty query", label, groupSnap)
		}
		afterOpen := source.counts()
		if afterOpen.books != beforeTrip.books+1 || afterOpen.groups != beforeTrip.groups ||
			afterOpen.authors != beforeTrip.authors || afterOpen.series != beforeTrip.series ||
			afterOpen.opens != beforeTrip.opens {
			t.Fatalf("%s source counts = %+v from %+v, want one exact FindBooks lookup only",
				label, afterOpen, beforeTrip)
		}
		call, ok := source.last("books")
		if !ok || call.query != destName || call.name != destName || call.scope != scope ||
			call.order != library.BookOrderSeries {
			t.Fatalf("%s lookup = %+v (ok=%t), want exact %q scope %d order %d",
				label, call, ok, destName, scope, library.BookOrderSeries)
		}
		oppositePrefix := "Series:"
		if scope == library.BookScopeSeries {
			oppositePrefix = "Author:"
		}
		absentTabs := []string{"[All]", "[Authors]", "[Series]", "[Title]", oppositePrefix}
		requireRealGUIGroupTab(t, g, loop, label+" one group tab", prefix,
			func() string {
				if wide {
					return ""
				}
				return destName
			}(),
			absentTabs, 60, expectLibrary)
		if wide {
			requireRealGUIGroupWideTab(t, g, loop, label+" wide group tab", prefix, destName, 60)
		}
		resultsFrame := realGUIUpdate(t, g, loop, label+" results frame", func() string {
			return realGUIFrameText(g, LibraryResultsView+"-frame")
		})
		if !strings.Contains(resultsFrame, "[Books:") || strings.Contains(resultsFrame, "Limit:") ||
			strings.Contains(resultsFrame, "Tab") {
			t.Errorf("%s results frame = %q, want group title without Limit or Tab hints", label, resultsFrame)
		}
		if !strings.Contains(groupSnap.searchInput, " Search:") {
			t.Errorf("%s group search input = %q, want empty focused field", label, groupSnap.searchInput)
		}

		// Tab and Shift+Tab do not switch tabs or issue requests inside a group.
		beforeTabs := source.counts()
		barrier.send(t, g, loop, master,
			realGUIBookMenuTab+realGUIBookMenuBacktab, label+" group tab keys")
		afterTabs := realGUIUpdate(t, g, loop, label+" tabs snapshot", func() realGUIBookMenuSnapshot {
			return snapshotRealGUIBookMenu(&r, g)
		})
		if afterTabs.groupName != destName || afterTabs.groupScope != scope ||
			afterTabs.mode != LibrarySearchAll || afterTabs.query != "" || afterTabs.sortOpen ||
			afterTabs.resultsFocused || afterTabs.currentView != LibrarySearchPane ||
			!afterTabs.cursor || !slices.Equal(afterTabs.bookKeys, groupSnap.bookKeys) {
			t.Fatalf("%s tab keys changed group: %+v", label, afterTabs)
		}
		if got := source.counts(); got != beforeTabs {
			t.Fatalf("%s tab keys made source calls: %+v -> %+v", label, beforeTabs, got)
		}
		requireRealGUIGroupTab(t, g, loop, label+" group tab after tabs", prefix,
			func() string {
				if wide {
					return ""
				}
				return destName
			}(),
			absentTabs, 60, expectLibrary)

		// Typing filters within the group using FindGroupBooks.
		writeRealGUIInput(t, master, "wind", label+" filter group books")
		waitRealGUI(t, g, loop, label+" group filtered", func() bool {
			s := r.libraryScreen
			if s == nil || s.Group == nil || s.Group.Name != destName || s.Group.Scope != scope {
				return false
			}
			return s.Query == "wind" && !s.Pending && s.Results.Err == nil &&
				len(s.Results.Books) == 1 &&
				s.Results.Books[0].ID.Key == groupKeyPrefix+"-wind.fb2" &&
				!s.ResultsFocused && g.Cursor
		})
		afterFilter := source.counts()
		if afterFilter.groups != beforeTabs.groups+1 || afterFilter.books != beforeTabs.books ||
			afterFilter.authors != beforeTabs.authors || afterFilter.series != beforeTabs.series ||
			afterFilter.opens != beforeTabs.opens {
			t.Fatalf("%s filter counts = %+v from %+v, want one FindGroupBooks request only",
				label, afterFilter, beforeTabs)
		}
		groupCall, ok := source.last("groups")
		if !ok || groupCall.query != "wind" || groupCall.name != destName ||
			groupCall.scope != scope || groupCall.order != library.BookOrderSeries {
			t.Fatalf("%s filter lookup = %+v (ok=%t), want query wind name %q scope %d order %d",
				label, groupCall, ok, destName, scope, library.BookOrderSeries)
		}

		// Esc from the filtered group restores the originating Title list.
		writeRealGUIInput(t, master, realGUIBookMenuEsc, label+" restore originating list")
		waitRealGUI(t, g, loop, label+" originating list restored", func() bool {
			s := r.libraryScreen
			if s == nil || s.Group != nil || s.BookMenu != nil || s.Pending ||
				s.Mode != LibrarySearchTitles || s.Query != initialQuery ||
				s.Order != library.BookOrderSeries || !s.ResultsFocused ||
				s.Selection != (OpenList{Selected: 0, Top: 0}) ||
				len(s.Results.Books) != 2 ||
				s.Results.Books[0].ID != menuEntry.ID ||
				s.Results.Books[1].ID != plainEntry.ID {
				return false
			}
			current := g.CurrentView()
			return current != nil && current.Name() == LibrarySearchPane && !g.Cursor
		})
		restored := realGUIUpdate(t, g, loop, label+" restored snapshot", func() realGUIBookMenuSnapshot {
			return snapshotRealGUIBookMenu(&r, g)
		})
		if restored.groupName != "" || restored.mode != LibrarySearchTitles || restored.sortOpen ||
			restored.query != initialQuery || restored.order != library.BookOrderSeries ||
			!restored.resultsFocused || restored.selection != (OpenList{Selected: 0, Top: 0}) ||
			!slices.Equal(restored.bookKeys, []string{menuEntry.ID.Key, plainEntry.ID.Key}) {
			t.Fatalf("%s restored list = %+v, want exact originating Title list", label, restored)
		}
		requireRealGUIAllTabs(t, g, loop, label+" restored Title tabs", "Title")
		if got := source.counts(); got != afterFilter {
			t.Fatalf("%s Esc from group made source calls: %+v -> %+v", label, afterFilter, got)
		}
	}

	// First trip: select the long wide coauthor destination.
	runTrip(t, "coauthor", coauthorName, library.BookScopeAuthor, 7, "Author:", true, false, "author")
	// Second trip: select the series destination.
	runTrip(t, "series", seriesName, library.BookScopeSeries, 8, "Series:", false, true, "series")

	// Select the metadata-less result and verify height 5 with
	// one divider.
	writeRealGUIInput(t, master, realGUIBookMenuDown, "select plain book")
	waitRealGUI(t, g, loop, "plain book selected", func() bool {
		s := r.libraryScreen
		return s != nil && s.Selection.Selected == 1
	})
	writeRealGUIInput(t, master, realGUIBookMenuEnter, "open plain book menu")
	waitRealGUIBookMenuOpen(t, &r, g, loop, "plain book menu open")
	plainSnap := realGUIUpdate(t, g, loop, "plain menu snapshot", func() realGUIBookMenuSnapshot {
		return snapshotRealGUIBookMenu(&r, g)
	})
	if !plainSnap.menuOpen || plainSnap.menuEntryID != plainEntry.ID ||
		plainSnap.menuSelected != 0 || plainSnap.menuTop != 0 ||
		len(plainSnap.menuDestinations) != 0 {
		t.Fatalf("plain book menu = %+v, want Open book only for %v", plainSnap, plainEntry.ID)
	}
	assertRealGUIBookMenuGeometry(t, "no destinations menu", plainSnap, 0)
	assertRealGUIBookMenuFrameCorners(t, g, loop, "no destinations menu", 48, 5)
	plainRender := waitRealGUIBookMenuRender(t, g, loop, "plain menu render", 3, func(render realGUIBookMenuRender) bool {
		return realGUIBookMenuRowHighlighted(render, 0, "Open book")
	})
	if !plainRender.ok || len(plainRender.rows) != 3 {
		t.Fatalf("no destinations menu render = %+v, want two actions and one divider", plainRender)
	}
	if got := strings.TrimSpace(plainRender.rows[0]); got != "Open book" ||
		!realGUIReverseContains(plainRender.reverse[0], "Open book") {
		t.Errorf("no destinations menu row = %q runs=%q, want highlighted Open book",
			got, plainRender.reverse[0])
	}
	assertRealGUIBookMenuDividers(t, g, loop, &r, glyph, 46, 1)
	checkWrap(realGUIBookMenuUp, "no destinations Up", 1, 0, "")
	checkWrap(realGUIBookMenuDown, "no destinations Down", 0, 0, "")
	writeRealGUIInput(t, master, realGUIBookMenuEnter, "attempt to load plain book")
	waitRealGUI(t, g, loop, "failed open keeps menu focused with diagnostic", func() bool {
		s := r.libraryScreen
		current := g.CurrentView()
		return s != nil && s.BookMenu != nil && s.BookMenu.EntryID == plainEntry.ID &&
			current != nil && current.Name() == LibraryBookMenuPane && !g.Cursor &&
			strings.Contains(current.Buffer(), "unexpected OpenWithLocation")
	})
	realGUIUpdate(t, g, loop, "check menu colors after failed open", func() bool {
		cells := termbox.CellBuffer()
		if cells[3*80+10].Fg == termbox.Attribute(r.activeTheme().FocusColor) {
			t.Error("failed open restored the catalog behind Book actions")
		}
		return true
	})
	writeRealGUIInput(t, master, realGUIBookMenuEsc, "dismiss plain book menu")
	waitRealGUI(t, g, loop, "plain book menu dismissed", func() bool {
		s := r.libraryScreen
		return s != nil && s.BookMenu == nil && s.Selection.Selected == 1 &&
			g.CurrentView() != nil && g.CurrentView().Name() == LibrarySearchPane
	})

	// Shrinking below the library minimum with the action menu open removes
	// its view and frame along with the library screen.
	writeRealGUIInput(t, master, realGUIBookMenuEnter, "reopen plain book menu for shrink")
	waitRealGUIBookMenuOpen(t, &r, g, loop, "plain book menu open before shrink")
	setRealGUITerminalSize(t, LibraryScreenMinWidth-1, LibraryScreenMinHeight-1)
	waitRealGUI(t, g, loop, "shrink below library minimum", func() bool {
		if w, h := g.Size(); w != LibraryScreenMinWidth-1 || h != LibraryScreenMinHeight-1 {
			return false
		}
		if r.libraryScreen != nil {
			return false
		}
		if _, err := g.View(LibraryBookMenuPane); err != gocui.ErrUnknownView {
			return false
		}
		if _, err := g.View(LibraryBookMenuPane + "-frame"); err != gocui.ErrUnknownView {
			return false
		}
		return true
	})
	shrinkSnap := realGUIUpdate(t, g, loop, "shrink snapshot", func() realGUIBookMenuSnapshot {
		return snapshotRealGUIBookMenu(&r, g)
	})
	if shrinkSnap.screenPresent || shrinkSnap.menuOpen ||
		shrinkSnap.menuViewPresent || shrinkSnap.menuFramePresent {
		t.Fatalf("shrink below minimum left menu state: %+v", shrinkSnap)
	}
	if current := shrinkSnap.currentView; current == LibraryBookMenuPane {
		t.Fatalf("shrink below minimum kept menu current view %q", current)
	}

	// Ctrl+C still quits while the action menu owns focus.
	setRealGUITerminalSize(t, 80, 24)
	waitRealGUI(t, g, loop, "restore terminal for ctrl-c", func() bool {
		w, h := g.Size()
		return w == 80 && h == 24
	})
	reopenedScreen := &LibrarySearchPresenter{
		Source: source.stub(),
		Entry:  entry,
		Mode:   LibrarySearchTitles,
		Query:  initialQuery,
		Order:  library.BookOrderSeries,
		Results: LibrarySearchResult{
			Books: books,
			Total: len(books),
		},
		Selection:      OpenList{Selected: 0, Top: 0},
		ResultsFocused: true,
	}
	realGUIUpdate(t, g, loop, "prepare ctrl-c screen", func() bool {
		r.enterLibraryScreen(reopenedScreen)
		return true
	})
	waitRealGUI(t, g, loop, "reopened screen ready for ctrl-c", func() bool {
		if r.libraryScreen != reopenedScreen {
			return false
		}
		current := g.CurrentView()
		if current == nil || current.Name() != LibrarySearchPane || g.Cursor {
			return false
		}
		_, resultsErr := g.View(LibraryResultsView)
		return resultsErr == nil
	})
	writeRealGUIInput(t, master, realGUIBookMenuEnter, "open menu for ctrl-c")
	waitRealGUIBookMenuOpen(t, &r, g, loop, "menu open for ctrl-c")
	writeRealGUIInput(t, master, "\x03", "ctrl-c quits with menu open")
	select {
	case <-loop.done:
		if !errors.Is(loop.err, gocui.ErrQuit) {
			t.Fatalf("Ctrl+C MainLoop error = %v, want ErrQuit", loop.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Ctrl+C did not quit while the book action menu was open")
	}
}

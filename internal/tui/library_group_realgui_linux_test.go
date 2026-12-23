//go:build linux

package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"ader/internal/book"
	"ader/internal/library"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
	"github.com/nsf/termbox-go"
)

const libraryGroupRealGUIEnv = "ADER_TUI_LIBRARY_GROUP_REAL_GUI"

const (
	realGUIGroupEnter   = "\r"
	realGUIGroupEsc     = "\x1b"
	realGUIGroupTab     = "\t"
	realGUIGroupBacktab = "\x1b[Z"
	realGUIGroupDown    = "\x1bOB"
	// realGUIGroupBarrierKey is a single-byte test-only key bound below so a key
	// following Tab or Shift+Tab proves that key was already processed.
	realGUIGroupBarrierKey = "\x14"
	realGUIGroupWidePair   = "漢字"
)

func TestLibraryGroupSearchRealGUI(t *testing.T) {
	if os.Getenv(libraryGroupRealGUIEnv) == "1" {
		testLibraryGroupSearchRealGUI(t)
		return
	}
	runRealGUITest(t, "TestLibraryGroupSearchRealGUI", 80, 24,
		[]string{libraryGroupRealGUIEnv + "=1"}, true)
}

type realGUIGroupCall struct {
	kind  string
	query string
	name  string
	scope library.BookScope
	order library.BookOrder
}

type realGUIGroupCounts struct {
	findBooks      int
	findGroupBooks int
	authors        int
	series         int
}

type realGUIGroupSource struct {
	mu          sync.Mutex
	calls       []realGUIGroupCall
	namesAuthor []string
	namesSeries []string
}

func (s *realGUIGroupSource) record(call realGUIGroupCall) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, call)
}

func (s *realGUIGroupSource) counts() realGUIGroupCounts {
	s.mu.Lock()
	defer s.mu.Unlock()
	var counts realGUIGroupCounts
	for _, call := range s.calls {
		switch call.kind {
		case "books":
			counts.findBooks++
		case "group":
			counts.findGroupBooks++
		case "authors":
			counts.authors++
		case "series":
			counts.series++
		}
	}
	return counts
}

func (s *realGUIGroupSource) last(kind string) (realGUIGroupCall, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.calls) - 1; i >= 0; i-- {
		if s.calls[i].kind == kind {
			return s.calls[i], true
		}
	}
	return realGUIGroupCall{}, false
}

func (s *realGUIGroupSource) groupBooks(scope library.BookScope, name string) []library.Entry {
	prefix := "author"
	metadata := book.Metadata{Authors: []string{name}, Title: "Wind Chaser"}
	if scope == library.BookScopeSeries {
		prefix = "series"
		metadata = book.Metadata{Series: name, Title: "Wind Chaser"}
	}
	second := metadata
	second.Title = "Wind Calm"
	return []library.Entry{
		{ID: library.EntryID{Source: "stub", Key: prefix + "-wind.fb2"}, Metadata: metadata},
		{ID: library.EntryID{Source: "stub", Key: prefix + "-calm.fb2"}, Metadata: second},
	}
}

func (s *realGUIGroupSource) stub() libraryScreenSourceStub {
	return libraryScreenSourceStub{
		findBooks: func(_ context.Context, text string, scope library.BookScope, order library.BookOrder) ([]library.Entry, int, error) {
			call := realGUIGroupCall{kind: "books", query: text, scope: scope, order: order}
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
			s.record(realGUIGroupCall{kind: "group", query: query, name: name, scope: scope, order: order})
			trimmed := strings.ToLower(strings.TrimSpace(query))
			if strings.HasPrefix(trimmed, "wind") {
				books := s.groupBooks(scope, name)
				return books, len(books), nil
			}
			return nil, 0, nil
		},
		author: func(_ context.Context, query string) ([]string, error) {
			s.record(realGUIGroupCall{kind: "authors", query: query})
			s.mu.Lock()
			defer s.mu.Unlock()
			return slices.Clone(s.namesAuthor), nil
		},
		series: func(_ context.Context, query string) ([]string, error) {
			s.record(realGUIGroupCall{kind: "series", query: query})
			s.mu.Lock()
			defer s.mu.Unlock()
			return slices.Clone(s.namesSeries), nil
		},
		open: func(context.Context, library.EntryID) (*book.Book, book.Location, error) {
			return nil, book.Location{}, errors.New("unexpected OpenWithLocation")
		},
	}
}

type realGUICell struct {
	ch      rune
	reverse bool
}

type realGUIRowSample struct {
	cells []realGUICell
	ok    bool
}

func sampleRealGUIRow(g *gocui.Gui, viewName string, row int) realGUIRowSample {
	width, height := termbox.Size()
	if width <= 0 || height <= 0 {
		return realGUIRowSample{}
	}
	x0, y0, x1, y1, err := g.ViewPosition(viewName)
	if err != nil {
		return realGUIRowSample{}
	}
	columns := x1 - x0 - 1
	if columns <= 0 || y1 <= y0 || row < 0 {
		return realGUIRowSample{}
	}
	y := y0 + 1 + row
	if y < 0 || y >= height {
		return realGUIRowSample{}
	}
	buffer := termbox.CellBuffer()
	if len(buffer) < width*height {
		return realGUIRowSample{}
	}
	cells := make([]realGUICell, columns)
	for column := 0; column < columns; column++ {
		x := x0 + 1 + column
		if x < 0 || x >= width {
			return realGUIRowSample{}
		}
		cell := buffer[y*width+x]
		cells[column] = realGUICell{ch: cell.Ch, reverse: cell.Fg&termbox.AttrReverse != 0}
	}
	return realGUIRowSample{cells: cells, ok: true}
}

func realGUICellsText(cells []realGUICell) string {
	var builder strings.Builder
	for column := 0; column < len(cells); column++ {
		cell := cells[column]
		if cell.ch == 0 {
			builder.WriteByte(' ')
			continue
		}
		builder.WriteRune(cell.ch)
		if runewidth.RuneWidth(cell.ch) == 2 {
			// Termbox paints a wide glyph across the following cell.
			column++
		}
	}
	return builder.String()
}

func realGUIRowReverseRuns(cells []realGUICell) []string {
	var runs []string
	var text strings.Builder
	active := false
	for _, cell := range cells {
		if cell.reverse {
			if cell.ch != 0 {
				text.WriteRune(cell.ch)
			} else {
				text.WriteByte(' ')
			}
			active = true
			continue
		}
		if active {
			runs = append(runs, text.String())
			text.Reset()
			active = false
		}
	}
	if active {
		runs = append(runs, text.String())
	}
	return runs
}

type realGUIGroupBarrier struct {
	count atomic.Int64
}

func newRealGUIGroupBarrier(t *testing.T, g *gocui.Gui) *realGUIGroupBarrier {
	t.Helper()
	barrier := &realGUIGroupBarrier{}
	if err := g.SetKeybinding(LibrarySearchPane, gocui.KeyCtrlT, gocui.ModNone, func(*gocui.Gui, *gocui.View) error {
		barrier.count.Add(1)
		return nil
	}); err != nil {
		t.Fatalf("bind group barrier key: %v", err)
	}
	return barrier
}

func (b *realGUIGroupBarrier) send(t *testing.T, g *gocui.Gui, loop *realGUILoop, master *os.File, input, label string) {
	t.Helper()
	want := b.count.Load() + 1
	writeRealGUIInput(t, master, input+realGUIGroupBarrierKey, label)
	waitRealGUI(t, g, loop, label, func() bool {
		return b.count.Load() == want
	})
}

func requireRealGUIGroupWideTab(t *testing.T, g *gocui.Gui, loop *realGUILoop, label, prefix, name string, width int) {
	t.Helper()
	sample := realGUIUpdate(t, g, loop, label, func() realGUIRowSample {
		return sampleRealGUIRow(g, LibrarySearchPane+"-frame", 0)
	})
	if !sample.ok {
		t.Fatalf("%s: could not sample group tab row", label)
	}
	cells := sample.cells
	if len(cells) != width {
		t.Fatalf("%s: group tab cells = %d, want %d", label, len(cells), width)
	}
	if got := cells[width-1].ch; got != '╮' {
		t.Errorf("%s: right corner column %d cell = %q, want ╮ in %q",
			label, width-1, got, realGUICellsText(cells))
	}
	inner := max(0, width-2)
	shown := "[" + prefix + " " + LibraryDisplayText(DisplayOpenText(name)) + "]"
	if runewidth.StringWidth(shown) > inner {
		shown = runewidth.Truncate(shown, inner, "")
	}
	pairIndex := strings.Index(shown, realGUIGroupWidePair)
	if pairIndex < 0 {
		t.Fatalf("%s: group label %q must show consecutive double-width %q", label, shown, realGUIGroupWidePair)
	}
	wantCells := []rune(PaneCells(shown))
	if 1+len(wantCells) > width-1 {
		t.Fatalf("%s: group label uses %d cells, exceeding border width %d", label, len(wantCells), width)
	}
	for offset, want := range wantCells {
		column := 1 + offset
		if got := cells[column].ch; got != want {
			t.Errorf("%s: label cell at column %d = %q, want %q in %q",
				label, column, got, want, shown)
		}
	}
	pair := []rune(realGUIGroupWidePair)
	wantPair := []rune{pair[0], ' ', pair[1], ' '}
	pairColumn := 1 + runewidth.StringWidth(shown[:pairIndex])
	for offset, want := range wantPair {
		column := pairColumn + offset
		var got rune
		if column >= 0 && column < len(cells) {
			got = cells[column].ch
		}
		if got != want {
			t.Errorf("%s: double-width cell at column %d = %q, want %q in %q",
				label, column, got, want, shown)
		}
	}
}

func requireRealGUIGroupTab(t *testing.T, g *gocui.Gui, loop *realGUILoop, label, prefix, fullName string, absent []string, width int, expectLibrary bool) {
	t.Helper()
	sample := realGUIUpdate(t, g, loop, label, func() realGUIRowSample {
		return sampleRealGUIRow(g, LibrarySearchPane+"-frame", 0)
	})
	if !sample.ok {
		t.Fatalf("%s: could not sample search frame border row", label)
	}
	cells := sample.cells
	if width > 0 && len(cells) != width {
		t.Errorf("%s: group tab border cells = %d, want %d", label, len(cells), width)
	}
	text := realGUICellsText(cells)
	if len([]rune(text)) < 2 || !strings.HasPrefix(text, "╭") || !strings.HasSuffix(text, "╮") {
		t.Errorf("%s: group tab border = %q, want intact corners", label, text)
	}
	if !strings.Contains(text, prefix) {
		t.Errorf("%s: group tab border = %q, want %q", label, text, prefix)
	}
	if fullName != "" && !strings.Contains(text, fullName) {
		t.Errorf("%s: group tab border = %q, want full name %q", label, text, fullName)
	}
	if expectLibrary && !strings.Contains(text, "Библиотека") {
		t.Errorf("%s: group tab border = %q, want library label", label, text)
	}
	for _, other := range absent {
		if strings.Contains(text, other) {
			t.Errorf("%s: group tab border = %q, must not contain other tab %q", label, text, other)
		}
	}
	runs := realGUIRowReverseRuns(cells)
	if len(runs) != 1 || !strings.Contains(runs[0], strings.Trim(prefix, "[]")) {
		t.Errorf("%s: highlighted group tab runs = %q in %q, want exactly one highlighted group tab containing %q",
			label, runs, text, prefix)
	}
}

func requireRealGUIAllTabs(t *testing.T, g *gocui.Gui, loop *realGUILoop, label, active string) {
	t.Helper()
	sample := realGUIUpdate(t, g, loop, label, func() realGUIRowSample {
		return sampleRealGUIRow(g, LibrarySearchPane+"-frame", 0)
	})
	if !sample.ok {
		t.Fatalf("%s: could not sample restored tab row", label)
	}
	cells := sample.cells
	text := realGUICellsText(cells)
	for _, tab := range []string{"[All]", "[Authors]", "[Series]", "[Title]"} {
		if !strings.Contains(text, tab) {
			t.Errorf("%s: restored tab row = %q, want %q", label, text, tab)
		}
	}
	runs := realGUIRowReverseRuns(cells)
	if len(runs) != 1 || !strings.Contains(runs[0], active) {
		t.Errorf("%s: restored highlighted tabs = %q in %q, want active %q", label, runs, text, active)
	}
}

type realGUIGroupScreen struct {
	query          string
	mode           LibrarySearchMode
	order          library.BookOrder
	resultsFocused bool
	pending        bool
	timer          bool
	cursor         bool
	groupName      string
	groupScope     library.BookScope
	books          []string
	names          []string
	selection      OpenList
	sortOpen       bool
	currentView    string
}

func snapshotRealGUIGroupScreen(r *AppPresenter, g *gocui.Gui) realGUIGroupScreen {
	snap := realGUIGroupScreen{cursor: g.Cursor}
	if current := g.CurrentView(); current != nil {
		snap.currentView = current.Name()
	}
	screen := r.libraryScreen
	if screen == nil {
		return snap
	}
	snap.query = screen.Query
	snap.mode = screen.Mode
	snap.order = screen.Order
	snap.resultsFocused = screen.ResultsFocused
	snap.pending = screen.Pending
	snap.timer = screen.Timer != nil
	snap.selection = screen.Selection
	snap.sortOpen = screen.SortMenu != nil
	snap.names = slices.Clone(screen.Results.Names)
	snap.books = make([]string, len(screen.Results.Books))
	for i := range screen.Results.Books {
		snap.books[i] = screen.Results.Books[i].ID.Key
	}
	if screen.Group != nil {
		snap.groupName = screen.Group.Name
		snap.groupScope = screen.Group.Scope
	}
	return snap
}

type realGUIGroupPhase struct {
	mode          LibrarySearchMode
	scope         library.BookScope
	parentQuery   string
	selectedIndex int
	selectedName  string
	parentNames   []string
	prefix        string
	tabWord       string
	otherTabs     []string
}

func runRealGUIGroupPhase(t *testing.T, g *gocui.Gui, loop *realGUILoop, master *os.File, r *AppPresenter, source *realGUIGroupSource, barrier *realGUIGroupBarrier, phase realGUIGroupPhase) {
	t.Helper()
	beforeEnter := source.counts()
	writeRealGUIInput(t, master, realGUIGroupEnter, phase.tabWord+" open group")
	waitRealGUI(t, g, loop, phase.tabWord+" group open", func() bool {
		s := r.libraryScreen
		if s == nil || s.Group == nil || s.Group.Name != phase.selectedName ||
			s.Group.Scope != phase.scope || s.Pending || s.Results.Err != nil {
			return false
		}
		return s.Mode == LibrarySearchAll && s.Query == "" && !s.ResultsFocused &&
			g.Cursor && g.CurrentView() != nil && g.CurrentView().Name() == LibrarySearchPane &&
			len(s.Results.Books) == 2
	})
	openSnap := realGUIUpdate(t, g, loop, phase.tabWord+" group snapshot", func() realGUIGroupScreen {
		return snapshotRealGUIGroupScreen(r, g)
	})
	if openSnap.query != "" || openSnap.mode != LibrarySearchAll || openSnap.resultsFocused ||
		!openSnap.cursor || openSnap.groupName != phase.selectedName ||
		openSnap.groupScope != phase.scope || openSnap.currentView != LibrarySearchPane ||
		openSnap.pending || openSnap.sortOpen || openSnap.selection != (OpenList{}) {
		t.Fatalf("%s group open snapshot = %+v, want empty query and focused field", phase.tabWord, openSnap)
	}
	afterEnter := source.counts()
	if afterEnter.findBooks != beforeEnter.findBooks+1 ||
		afterEnter.findGroupBooks != beforeEnter.findGroupBooks ||
		afterEnter.authors != beforeEnter.authors || afterEnter.series != beforeEnter.series {
		t.Fatalf("%s group open counts = %+v from %+v, want one exact FindBooks lookup only",
			phase.tabWord, afterEnter, beforeEnter)
	}
	bookCall, ok := source.last("books")
	if !ok || bookCall.query != phase.selectedName || bookCall.name != phase.selectedName ||
		bookCall.scope != phase.scope || bookCall.order != LibraryDefaultOrder {
		t.Fatalf("%s open lookup call = %+v, want exact %q scope %d order %d",
			phase.tabWord, bookCall, phase.selectedName, phase.scope, LibraryDefaultOrder)
	}
	requireRealGUIGroupTab(t, g, loop, phase.tabWord+" group tab", phase.prefix,
		phase.selectedName, phase.otherTabs, 60, true)
	requireRealGUIGroupWideTab(t, g, loop, phase.tabWord+" fitting group label", phase.prefix,
		phase.selectedName, 60)
	frames := realGUIUpdate(t, g, loop, phase.tabWord+" group frames", func() [2]string {
		return [2]string{
			realGUIFrameText(g, LibrarySearchPane+"-frame"),
			realGUIFrameText(g, LibraryResultsView+"-frame"),
		}
	})
	wantResultsTitle := "[Books: " + PaneCells(phase.selectedName) + "] 2"
	if !strings.Contains(frames[1], wantResultsTitle) {
		t.Errorf("%s group results frame = %q, want %q", phase.tabWord, frames[1], wantResultsTitle)
	}
	if strings.Contains(frames[1], "Tab") || strings.Contains(frames[1], "Shift+Tab") {
		t.Errorf("%s group results frame = %q, must not advertise tab switching", phase.tabWord, frames[1])
	}

	// Tab and Shift+Tab cannot change the active tab, state or issue another
	// request. Each key is followed by a barrier key proving it was processed.
	for _, tab := range []struct {
		name  string
		input string
	}{
		{name: "Tab", input: realGUIGroupTab},
		{name: "Shift+Tab", input: realGUIGroupBacktab},
	} {
		beforeTab := source.counts()
		barrier.send(t, g, loop, master, tab.input, phase.tabWord+" "+tab.name+" barrier")
		tabSnap := realGUIUpdate(t, g, loop, phase.tabWord+" "+tab.name+" snapshot", func() realGUIGroupScreen {
			return snapshotRealGUIGroupScreen(r, g)
		})
		if tabSnap.mode != LibrarySearchAll || tabSnap.query != "" ||
			tabSnap.groupName != phase.selectedName || tabSnap.groupScope != phase.scope ||
			tabSnap.resultsFocused || !tabSnap.cursor || tabSnap.pending || tabSnap.timer ||
			tabSnap.sortOpen || tabSnap.currentView != LibrarySearchPane ||
			tabSnap.selection != (OpenList{}) || len(tabSnap.books) != 2 {
			t.Fatalf("%s %s state = %+v, want unchanged open group", phase.tabWord, tab.name, tabSnap)
		}
		if got := source.counts(); got != beforeTab {
			t.Fatalf("%s %s issued source calls: %+v -> %+v", phase.tabWord, tab.name, beforeTab, got)
		}
		requireRealGUIGroupTab(t, g, loop, phase.tabWord+" "+tab.name+" tab", phase.prefix,
			phase.selectedName, phase.otherTabs, 60, true)
	}

	beforeInput := source.counts()
	writeRealGUIInput(t, master, "wind", phase.tabWord+" filter")
	waitRealGUI(t, g, loop, phase.tabWord+" group filtered", func() bool {
		s := r.libraryScreen
		return s != nil && s.Group != nil && s.Group.Name == phase.selectedName &&
			s.Mode == LibrarySearchAll && s.Query == "wind" && !s.Pending &&
			s.Results.Err == nil && len(s.Results.Books) == 2 && !s.ResultsFocused &&
			g.Cursor && g.CurrentView() != nil && g.CurrentView().Name() == LibrarySearchPane
	})
	afterFilter := source.counts()
	if afterFilter.findGroupBooks != beforeInput.findGroupBooks+1 ||
		afterFilter.findBooks != beforeInput.findBooks ||
		afterFilter.authors != beforeInput.authors || afterFilter.series != beforeInput.series {
		t.Fatalf("%s filter counts = %+v from %+v, want one FindGroupBooks request only",
			phase.tabWord, afterFilter, beforeInput)
	}
	groupCall, ok := source.last("group")
	if !ok || groupCall.query != "wind" || groupCall.name != phase.selectedName ||
		groupCall.scope != phase.scope || groupCall.order != LibraryDefaultOrder {
		t.Fatalf("%s filter call = %+v, want query wind name %q scope %d order %d",
			phase.tabWord, groupCall, phase.selectedName, phase.scope, LibraryDefaultOrder)
	}
	requireRealGUIGroupTab(t, g, loop, phase.tabWord+" filtered tab", phase.prefix,
		phase.selectedName, phase.otherTabs, 60, true)

	// Down moves focus to a nonempty list without advancing selection; slash
	// returns focus to the input without clearing it or leaving the group.
	writeRealGUIInput(t, master, realGUIGroupDown, phase.tabWord+" focus group list")
	waitRealGUI(t, g, loop, phase.tabWord+" group list focused", func() bool {
		s := r.libraryScreen
		return s != nil && s.Group != nil && s.ResultsFocused && s.Selection.Selected == 0 &&
			len(s.Results.Books) >= 2 && !g.Cursor
	})
	focusSnap := realGUIUpdate(t, g, loop, phase.tabWord+" focused snapshot", func() realGUIGroupScreen {
		return snapshotRealGUIGroupScreen(r, g)
	})
	if focusSnap.mode != LibrarySearchAll || focusSnap.query != "wind" ||
		focusSnap.groupName != phase.selectedName || focusSnap.groupScope != phase.scope ||
		len(focusSnap.books) < 2 || !focusSnap.resultsFocused ||
		focusSnap.selection.Selected != 0 || focusSnap.selection.Top != 0 ||
		focusSnap.cursor || focusSnap.sortOpen {
		t.Fatalf("%s Down focus state = %+v, want focused filtered group with at least two results and unchanged selection",
			phase.tabWord, focusSnap)
	}
	focusedFrame := realGUIUpdate(t, g, loop, phase.tabWord+" focused footer", func() string {
		return realGUIFrameText(g, LibraryResultsView+"-frame")
	})
	if strings.Contains(focusedFrame, "Tab") || !strings.Contains(focusedFrame, "s Sort") {
		t.Errorf("%s focused group results frame = %q, want s Sort and no tab hints", phase.tabWord, focusedFrame)
	}
	if got := source.counts(); got != afterFilter {
		t.Fatalf("%s Down made source calls: %+v -> %+v", phase.tabWord, afterFilter, got)
	}

	writeRealGUIInput(t, master, "/", phase.tabWord+" slash focus input")
	waitRealGUI(t, g, loop, phase.tabWord+" group input focused", func() bool {
		s := r.libraryScreen
		return s != nil && s.Group != nil && !s.ResultsFocused && s.Query == "wind" &&
			s.Selection.Selected == 0 && g.Cursor &&
			g.CurrentView() != nil && g.CurrentView().Name() == LibrarySearchPane
	})
	slashSnap := realGUIUpdate(t, g, loop, phase.tabWord+" slash snapshot", func() realGUIGroupScreen {
		return snapshotRealGUIGroupScreen(r, g)
	})
	if slashSnap.mode != LibrarySearchAll || slashSnap.query != "wind" ||
		slashSnap.groupName != phase.selectedName || slashSnap.groupScope != phase.scope ||
		len(slashSnap.books) != 2 || slashSnap.selection.Selected != 0 {
		t.Fatalf("%s slash focus state = %+v, want preserved group query and selection", phase.tabWord, slashSnap)
	}
	if got := source.counts(); got != afterFilter {
		t.Fatalf("%s slash made source calls: %+v -> %+v", phase.tabWord, afterFilter, got)
	}

	// s is literal in the input field.
	writeRealGUIInput(t, master, "s", phase.tabWord+" literal s in group input")
	waitRealGUI(t, g, loop, phase.tabWord+" group input s literal", func() bool {
		s := r.libraryScreen
		return s != nil && s.Group != nil && s.Query == "winds" && !s.Pending &&
			len(s.Results.Books) == 2 && s.SortMenu == nil && !s.ResultsFocused && g.Cursor
	})
	afterInputS := source.counts()
	if afterInputS.findGroupBooks != afterFilter.findGroupBooks+1 ||
		afterInputS.findBooks != afterFilter.findBooks {
		t.Fatalf("%s literal s counts = %+v from %+v, want one filtered request", phase.tabWord, afterInputS, afterFilter)
	}
	groupCall, ok = source.last("group")
	if !ok || groupCall.query != "winds" || groupCall.name != phase.selectedName ||
		groupCall.scope != phase.scope || groupCall.order != LibraryDefaultOrder {
		t.Fatalf("%s literal s call = %+v, want query winds name %q scope %d", phase.tabWord, groupCall, phase.selectedName, phase.scope)
	}

	// s opens sorting when the nonempty list has focus; Esc closes the menu
	// without leaving the group.
	writeRealGUIInput(t, master, realGUIGroupDown, phase.tabWord+" refocus group list")
	waitRealGUI(t, g, loop, phase.tabWord+" group list refocused", func() bool {
		s := r.libraryScreen
		return s != nil && s.Group != nil && s.ResultsFocused && s.Query == "winds" && !g.Cursor
	})
	writeRealGUIInput(t, master, "s", phase.tabWord+" open group sort")
	waitRealGUI(t, g, loop, phase.tabWord+" group sort open", func() bool {
		s := r.libraryScreen
		return s != nil && s.Group != nil && s.SortMenu != nil && s.ResultsFocused
	})
	if got := source.counts(); got != afterInputS {
		t.Fatalf("%s opening group sort made source calls: %+v -> %+v", phase.tabWord, afterInputS, got)
	}
	writeRealGUIInput(t, master, realGUIGroupEsc, phase.tabWord+" dismiss group sort")
	waitRealGUI(t, g, loop, phase.tabWord+" group sort dismissed", func() bool {
		s := r.libraryScreen
		return s != nil && s.Group != nil && s.SortMenu == nil && s.ResultsFocused &&
			s.Query == "winds" && len(s.Results.Books) == 2
	})
	dismissSnap := realGUIUpdate(t, g, loop, phase.tabWord+" sort dismissed snapshot", func() realGUIGroupScreen {
		return snapshotRealGUIGroupScreen(r, g)
	})
	if dismissSnap.mode != LibrarySearchAll || dismissSnap.groupName != phase.selectedName ||
		dismissSnap.groupScope != phase.scope || dismissSnap.currentView != LibrarySearchPane ||
		!dismissSnap.resultsFocused || dismissSnap.cursor || dismissSnap.pending {
		t.Fatalf("%s sort dismissed snapshot = %+v, want group still open with list focus", phase.tabWord, dismissSnap)
	}
	if got := source.counts(); got != afterInputS {
		t.Fatalf("%s dismissing sort made source calls: %+v -> %+v", phase.tabWord, afterInputS, got)
	}

	// Narrow width clips the long group tab without leaking other tabs or
	// damaging the frame.
	setRealGUITerminalSize(t, 36, 14)
	_, _, narrowWidth, _, narrowOK := LibraryScreenRect(36, 14)
	if !narrowOK {
		t.Fatal("36x14 terminal must fit the library screen")
	}
	waitRealGUI(t, g, loop, phase.tabWord+" narrow geometry", func() bool {
		width, height := g.Size()
		if width != 36 || height != 14 {
			return false
		}
		sample := sampleRealGUIRow(g, LibrarySearchPane+"-frame", 0)
		return sample.ok && len(sample.cells) == narrowWidth
	})
	narrowSample := realGUIUpdate(t, g, loop, phase.tabWord+" narrow frame", func() realGUIRowSample {
		return sampleRealGUIRow(g, LibrarySearchPane+"-frame", 0)
	})
	if !narrowSample.ok {
		t.Fatal("could not sample narrow group tab row")
	}
	narrowCells := narrowSample.cells
	requireRealGUIGroupTab(t, g, loop, phase.tabWord+" narrow clipped tab", phase.prefix,
		"", phase.otherTabs, narrowWidth, false)
	requireRealGUIGroupWideTab(t, g, loop, phase.tabWord+" clipped group label", phase.prefix,
		phase.selectedName, narrowWidth)
	narrowText := realGUICellsText(narrowCells)
	if strings.Contains(narrowText, phase.selectedName) {
		t.Errorf("%s narrow tab = %q, want long name clipped", phase.tabWord, narrowText)
	}
	narrowSnap := realGUIUpdate(t, g, loop, phase.tabWord+" narrow snapshot", func() realGUIGroupScreen {
		return snapshotRealGUIGroupScreen(r, g)
	})
	if narrowSnap.groupName != phase.selectedName || narrowSnap.query != "winds" ||
		len(narrowSnap.books) != 2 || narrowSnap.mode != LibrarySearchAll {
		t.Fatalf("%s narrow resize damaged group state: %+v", phase.tabWord, narrowSnap)
	}
	setRealGUITerminalSize(t, 80, 24)
	waitRealGUI(t, g, loop, phase.tabWord+" restore width", func() bool {
		width, height := g.Size()
		if width != 80 || height != 24 {
			return false
		}
		sample := sampleRealGUIRow(g, LibrarySearchPane+"-frame", 0)
		return sample.ok && len(sample.cells) == 60
	})
	requireRealGUIGroupTab(t, g, loop, phase.tabWord+" restored wide tab", phase.prefix,
		phase.selectedName, phase.otherTabs, 60, true)

	// Esc restores the prior name tab, query, selected name and focus without
	// issuing another name search.
	beforeEsc := source.counts()
	writeRealGUIInput(t, master, realGUIGroupEsc, phase.tabWord+" restore name tab")
	waitRealGUI(t, g, loop, phase.tabWord+" name tab restored", func() bool {
		s := r.libraryScreen
		return s != nil && s.Group == nil && s.Mode == phase.mode &&
			s.Query == phase.parentQuery && !s.Pending && !s.ResultsFocused &&
			s.Selection.Selected == phase.selectedIndex &&
			slices.Equal(s.Results.Names, phase.parentNames) &&
			g.Cursor && g.CurrentView() != nil && g.CurrentView().Name() == LibrarySearchPane
	})
	restored := realGUIUpdate(t, g, loop, phase.tabWord+" restored snapshot", func() realGUIGroupScreen {
		return snapshotRealGUIGroupScreen(r, g)
	})
	if restored.mode != phase.mode || restored.query != phase.parentQuery ||
		restored.order != LibraryDefaultOrder || restored.resultsFocused || !restored.cursor ||
		restored.groupName != "" || len(restored.books) != 0 ||
		!slices.Equal(restored.names, phase.parentNames) ||
		restored.selection.Selected != phase.selectedIndex ||
		restored.names[restored.selection.Selected] != phase.selectedName {
		t.Fatalf("%s restored state = %+v, want tab %v query %q name %q",
			phase.tabWord, restored, phase.mode, phase.parentQuery, phase.selectedName)
	}
	if got := source.counts(); got != beforeEsc {
		t.Fatalf("%s Esc restored names but made source calls: %+v -> %+v", phase.tabWord, beforeEsc, got)
	}
	requireRealGUIAllTabs(t, g, loop, phase.tabWord+" restored tabs", phase.tabWord)
	inputText := realGUIUpdate(t, g, loop, phase.tabWord+" restored input", func() string {
		return realGUIFrameText(g, LibrarySearchPane)
	})
	if !strings.Contains(inputText, phase.parentQuery) {
		t.Errorf("%s restored input = %q, want parent query %q", phase.tabWord, inputText, phase.parentQuery)
	}
	restoredFrame := realGUIUpdate(t, g, loop, phase.tabWord+" restored results", func() string {
		return realGUIFrameText(g, LibraryResultsView+"-frame")
	})
	if !strings.Contains(restoredFrame, "Tab/Shift+Tab") || !strings.Contains(restoredFrame, "["+phase.tabWord+"]") {
		t.Errorf("%s restored results frame = %q, want %s tab hints", phase.tabWord, restoredFrame, phase.tabWord)
	}
}

func testLibraryGroupSearchRealGUI(t *testing.T) {
	master := os.NewFile(3, "pty-master")
	if master == nil {
		t.Fatal("missing PTY master descriptor")
	}
	defer master.Close()

	namesAuthors := []string{"Первый Автор", "Длинное 漢字 Имя Автора Для Клипа", "Третий Автор"}
	namesSeries := []string{"Первая Серия", "Длинное 漢字 Серии Для Клипа", "Третья Серия"}
	source := &realGUIGroupSource{namesAuthor: namesAuthors, namesSeries: namesSeries}

	g, err := gocui.NewGui(gocui.Output256)
	if err != nil {
		t.Fatalf("gocui.NewGui: %v", err)
	}
	var r AppPresenter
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

	r = AppPresenter{themeIndex: ThemeIndexForID(DefaultThemeID)}
	screen := &LibrarySearchPresenter{
		Source: source.stub(),
		Entry:  library.RegistryEntry{Name: "Библиотека", Path: "/library"},
		Mode:   LibrarySearchAuthors,
		Query:  "grp",
		Order:  LibraryDefaultOrder,
		Results: LibrarySearchResult{
			Names: namesAuthors,
			Total: len(namesAuthors),
		},
		Selection: OpenList{Selected: 1},
	}
	r.enterLibraryScreen(screen)
	if err := terminalForTest(&r).bindKeys(g); err != nil {
		t.Fatalf("bindKeys: %v", err)
	}
	barrier := newRealGUIGroupBarrier(t, g)
	loop = startRealGUILoop(g)
	waitRealGUI(t, g, loop, "initial author name tab", func() bool {
		s := r.libraryScreen
		return s != nil && s.Mode == LibrarySearchAuthors && g.Cursor &&
			g.CurrentView() != nil && g.CurrentView().Name() == LibrarySearchPane &&
			strings.Contains(realGUIFrameText(g, LibrarySearchPane+"-frame"), "[Authors]")
	})

	runRealGUIGroupPhase(t, g, loop, master, &r, source, barrier, realGUIGroupPhase{
		mode:          LibrarySearchAuthors,
		scope:         library.BookScopeAuthor,
		parentQuery:   "grp",
		selectedIndex: 1,
		selectedName:  namesAuthors[1],
		parentNames:   namesAuthors,
		prefix:        "Author:",
		tabWord:       "Authors",
		otherTabs:     []string{"[All]", "[Series]", "[Title]", "Series:"},
	})

	writeRealGUIInput(t, master, realGUIGroupTab, "switch to series names")
	waitRealGUI(t, g, loop, "series name tab ready", func() bool {
		s := r.libraryScreen
		return s != nil && s.Mode == LibrarySearchSeries && s.Query == "grp" && !s.Pending &&
			slices.Equal(s.Results.Names, namesSeries) &&
			g.CurrentView() != nil && g.CurrentView().Name() == LibrarySearchPane && g.Cursor
	})
	writeRealGUIInput(t, master, realGUIGroupDown, "select long series name")
	waitRealGUI(t, g, loop, "series name selected", func() bool {
		s := r.libraryScreen
		return s != nil && s.Mode == LibrarySearchSeries && s.Selection.Selected == 1
	})

	runRealGUIGroupPhase(t, g, loop, master, &r, source, barrier, realGUIGroupPhase{
		mode:          LibrarySearchSeries,
		scope:         library.BookScopeSeries,
		parentQuery:   "grp",
		selectedIndex: 1,
		selectedName:  namesSeries[1],
		parentNames:   namesSeries,
		prefix:        "Series:",
		tabWord:       "Series",
		otherTabs:     []string{"[All]", "[Authors]", "[Title]", "Author:"},
	})
}

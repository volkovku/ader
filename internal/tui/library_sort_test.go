package tui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"ader/internal/book"
	"ader/internal/library"

	"github.com/jroimartin/gocui"
)

type librarySortRequest struct {
	ctx   context.Context
	text  string
	scope library.BookScope
	order library.BookOrder
}

type librarySortReply struct {
	books []library.Entry
	err   error
}

type librarySortTestSource struct {
	calls         chan librarySortRequest
	replies       chan librarySortReply
	finished      chan librarySortRequest
	authorQueries chan string
	seriesQueries chan string
	authorNames   []string
	seriesNames   []string
}

func newLibrarySortTestSource() *librarySortTestSource {
	return &librarySortTestSource{
		calls:         make(chan librarySortRequest, 16),
		replies:       make(chan librarySortReply, 16),
		finished:      make(chan librarySortRequest, 16),
		authorQueries: make(chan string, 16),
		seriesQueries: make(chan string, 16),
	}
}

func (s *librarySortTestSource) stub() libraryScreenSourceStub {
	return libraryScreenSourceStub{
		findBooks: func(ctx context.Context, text string, scope library.BookScope, order library.BookOrder) ([]library.Entry, int, error) {
			request := librarySortRequest{ctx: ctx, text: text, scope: scope, order: order}
			s.calls <- request
			select {
			case reply := <-s.replies:
				s.finished <- request
				if ctx.Err() != nil {
					return nil, 0, ctx.Err()
				}
				return reply.books, len(reply.books), reply.err
			case <-ctx.Done():
				s.finished <- request
				return nil, 0, ctx.Err()
			}
		},
		author: func(_ context.Context, query string) ([]string, error) {
			s.authorQueries <- query
			return slices.Clone(s.authorNames), nil
		},
		series: func(_ context.Context, query string) ([]string, error) {
			s.seriesQueries <- query
			return slices.Clone(s.seriesNames), nil
		},
		open: func(context.Context, library.EntryID) (*book.Book, book.Location, error) {
			return nil, book.Location{}, errors.New("unexpected OpenWithLocation")
		},
	}
}

func librarySortCallbacks() (func(func()), <-chan func()) {
	callbacks := make(chan func(), 16)
	return func(apply func()) { callbacks <- apply }, callbacks
}

func librarySortEntry(key, title, author string) library.Entry {
	return library.Entry{
		ID:       library.EntryID{Source: "stub", Key: key},
		Metadata: book.Metadata{Title: title, Authors: []string{author}},
	}
}

func librarySortKeys(entries []library.Entry) []string {
	keys := make([]string, len(entries))
	for i, entry := range entries {
		keys[i] = entry.ID.Key
	}
	return keys
}

const (
	librarySortFixtureQuery = "sort"
	librarySortExactCount   = library.SearchResultLimit + 20
)

func librarySortExactKey(index int) string {
	return fmt.Sprintf("catalog.zip\x00exact-%03d.fb2", index)
}

func librarySortLateKey() string {
	return "catalog.zip\x00late.fb2"
}

func librarySortSeriesFirstKey() string {
	return "catalog.zip\x00series-first.fb2"
}

func librarySortTitleFirstKey() string {
	return "catalog.zip\x00title-first.fb2"
}

func librarySortExactKeys(start, end int) []string {
	if start > end {
		return nil
	}
	keys := make([]string, 0, end-start+1)
	for index := start; index <= end; index++ {
		keys = append(keys, librarySortExactKey(index))
	}
	return keys
}

func librarySortAuthorKeys() []string {
	keys := []string{librarySortLateKey(), librarySortExactKey(1), librarySortExactKey(0)}
	return append(keys, librarySortExactKeys(2, library.SearchResultLimit-2)...)
}

func librarySortSeriesKeys() []string {
	keys := []string{
		librarySortSeriesFirstKey(),
		librarySortLateKey(),
		librarySortTitleFirstKey(),
		librarySortExactKey(1),
		librarySortExactKey(0),
	}
	return append(keys, librarySortExactKeys(2, library.SearchResultLimit-4)...)
}

func librarySortTitleKeys() []string {
	keys := []string{librarySortTitleFirstKey(), librarySortExactKey(0), librarySortSeriesFirstKey()}
	return append(keys, librarySortExactKeys(2, library.SearchResultLimit-2)...)
}

func writeLibrarySortFixture(t *testing.T, root string) {
	t.Helper()
	rows := make([]string, 0, librarySortExactCount+3)
	for index := 0; index < librarySortExactCount; index++ {
		author := fmt.Sprintf("Sort Author %03d", index)
		title := fmt.Sprintf("Sort Book %03d", index)
		series := fmt.Sprintf("Series %03d", index)
		number := ""
		switch index {
		case 0:
			author = "Sort Author 000"
			title = "Alpha Sort Book 000"
			series = "Numeric Series"
			number = "10"
		case 1:
			author = "Sort Author 000"
			title = "Zeta Sort Book 001"
			series = "Numeric Series"
			number = "2"
		}
		rows = append(rows, tuiINPXRow(author, title, series, number,
			fmt.Sprintf("exact-%03d", index), "fb2", "0", "0"))
	}
	rows = append(rows,
		tuiINPXRow("Aaa Late", "Книга sorting", "Mmm Series", "", "late", "fb2", "0", "0"),
		tuiINPXRow("Zzz Author B", "Nnn sorting", "Aaa Series", "", "series-first", "fb2", "0", "0"),
		tuiINPXRow("Zzz Author C", "Aaa sorting", "Mmm Series", "", "title-first", "fb2", "0", "0"),
	)
	writeTUIZipFile(t, filepath.Join(root, "catalog.inpx"),
		tuiZipEntry{name: "structure.info", data: []byte("AUTHOR;TITLE;SERIES;SERNO;FILE;EXT;LIBID;DEL")},
		tuiZipEntry{name: "catalog.inp", data: []byte(strings.Join(rows, "\n"))},
	)
}

type librarySortRecordingSource struct {
	LibraryScreenSource
	mu    sync.Mutex
	calls []librarySortRequest
}

func (s *librarySortRecordingSource) FindBooks(ctx context.Context, text string, scope library.BookScope, order library.BookOrder) ([]library.Entry, int, error) {
	s.mu.Lock()
	s.calls = append(s.calls, librarySortRequest{ctx: ctx, text: text, scope: scope, order: order})
	s.mu.Unlock()
	return s.LibraryScreenSource.FindBooks(ctx, text, scope, order)
}

func (s *librarySortRecordingSource) list() []librarySortRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.calls)
}

func assertLibrarySortNoCall(t *testing.T, source *librarySortTestSource, label string) {
	t.Helper()
	select {
	case call := <-source.calls:
		t.Fatalf("%s: unexpected FindBooks(%q, scope %d, order %d)", label, call.text, call.scope, call.order)
	default:
	}
}

func assertLibrarySortNoCallback(t *testing.T, callbacks <-chan func(), label string) {
	t.Helper()
	select {
	case <-callbacks:
		t.Fatalf("%s: unexpected queued callback", label)
	default:
	}
}

func setLibrarySortViews(t *testing.T, g *gocui.Gui) {
	t.Helper()
	for _, view := range []struct {
		name           string
		x0, y0, x1, y1 int
	}{
		{LibrarySearchPane, 0, 0, 21, 4},
		{LibraryResultsView, 0, 4, 21, 11},
		{LibrarySortPane, 2, 2, 22, 9},
		{LibrarySortPane + "-frame", 1, 1, 23, 10},
	} {
		if _, err := g.SetView(view.name, view.x0, view.y0, view.x1, view.y1); err != nil && err != gocui.ErrUnknownView {
			t.Fatalf("create %s view: %v", view.name, err)
		}
	}
	if _, err := g.SetCurrentView(LibrarySortPane); err != nil {
		t.Fatal(err)
	}
	g.Cursor = false
}

func assertLibrarySortViewClosed(t *testing.T, g *gocui.Gui, label string) {
	t.Helper()
	current := g.CurrentView()
	if current == nil || current.Name() != LibrarySearchPane {
		t.Fatalf("%s: current view = %v, want %s", label, current, LibrarySearchPane)
	}
	for _, name := range []string{LibrarySortPane, LibrarySortPane + "-frame"} {
		if _, err := g.View(name); err != gocui.ErrUnknownView {
			t.Errorf("%s: sort view %q remains with error %v", label, name, err)
		}
	}
}

func TestTC04_LibrarySortMenuFocusCancelAndCommit(t *testing.T) {
	const query = "s"
	source := newLibrarySortTestSource()
	books := []library.Entry{
		librarySortEntry("s-1.fb2", "Sierra song", "Sam"),
		librarySortEntry("s-2.fb2", "Samba story", "Sue"),
		librarySortEntry("s-3.fb2", "Sonata", "Stas"),
	}
	screen := &LibrarySearchPresenter{
		Source:  source.stub(),
		Mode:    LibrarySearchAll,
		Query:   "",
		Order:   library.BookOrderSeries,
		Results: LibrarySearchResult{Books: books},
		Selection: OpenList{
			Selected: 1,
			Top:      1,
		},
	}
	defer screen.CancelSearch()

	// Typing s in the query is literal input, not a sort shortcut.
	if !screen.Edit(0, 's') || screen.Query != query {
		t.Fatalf("query edit left query %q, want %q", screen.Query, query)
	}
	if screen.Order != library.BookOrderSeries || screen.ResultsFocused || screen.SortMenu != nil {
		t.Fatalf("query edit changed sort/focus state: order=%d resultsFocused=%t menu=%+v",
			screen.Order, screen.ResultsFocused, screen.SortMenu)
	}
	screen.Results = LibrarySearchResult{Books: books}
	screen.Selection = OpenList{Selected: 1, Top: 1}
	screen.ResultsFocused = true

	if entry, ok := screen.SelectedBook(); !ok || entry.ID.Key != "s-2.fb2" {
		t.Fatalf("selected book = %v (%t), want s-2.fb2 in populated list", entry.ID, ok)
	}
	screen.Move(1)
	screen.Move(-10)
	if entry, ok := screen.SelectedBook(); !ok || entry.ID.Key != "s-1.fb2" {
		t.Fatalf("list focus clamping selected %v (%t), want s-1.fb2", entry.ID, ok)
	}
	screen.Selection = OpenList{Selected: 1, Top: 1}

	// While the modal owns focus, global reader shortcuts must not edit the
	// underlying query, open help, or trigger reader/narration actions.
	screen.SortMenu = &LibrarySortMenu{Selected: library.BookOrderTitle}
	beforeBooks := slices.Clone(screen.Results.Books)
	beforeSelection := screen.Selection
	r := AppPresenter{libraryScreen: screen}
	readerRan := false
	for _, handler := range []struct {
		name string
		run  func() error
	}{
		{"reader key o", func() error {
			return terminalForTest(&r).readerKey('o', func(*gocui.Gui, *gocui.View) error {
				readerRan = true
				return nil
			})(nil, nil)
		}},
		{"reader key s", func() error {
			return terminalForTest(&r).readerKey('s', func(*gocui.Gui, *gocui.View) error {
				readerRan = true
				return nil
			})(nil, nil)
		}},
		{"help", func() error { return terminalForTest(&r).toggleHelp(nil, nil) }},
		{"narration space", func() error { return terminalForTest(&r).toggleNarrationPause(nil, nil) }},
	} {
		if err := handler.run(); err != nil {
			t.Fatalf("modal %s handler: %v", handler.name, err)
		}
		if screen.Query != query || screen.Order != library.BookOrderSeries || screen.ResultsFocused != true ||
			screen.SortMenu == nil || !reflect.DeepEqual(screen.Results.Books, beforeBooks) || screen.Selection != beforeSelection ||
			readerRan || r.HelpOpen {
			t.Fatalf("modal %s leaked: query=%q order=%d focused=%t menu=%+v selection=%+v readerRan=%t help=%t",
				handler.name, screen.Query, screen.Order, screen.ResultsFocused, screen.SortMenu,
				screen.Selection, readerRan, r.HelpOpen)
		}
	}

	// Cancel ignores the highlighted option and restores focus without requery.
	g := newLibrarySortGUI(t)
	setLibrarySortViews(t, g)
	beforeQuery, beforeOrder := screen.Query, screen.Order
	beforeFocused := screen.ResultsFocused
	beforeSelection = screen.Selection
	beforeBooks = slices.Clone(screen.Results.Books)
	if err := terminalForTest(&r).closeLibrarySort(g, false); err != nil {
		t.Fatalf("cancel closeLibrarySort: %v", err)
	}
	if screen.SortMenu != nil || screen.Query != beforeQuery || screen.Order != beforeOrder ||
		screen.ResultsFocused != beforeFocused || screen.Selection != beforeSelection ||
		!reflect.DeepEqual(screen.Results.Books, beforeBooks) {
		t.Fatalf("cancel changed state: menu=%+v query=%q order=%d focused=%t selection=%+v books=%v",
			screen.SortMenu, screen.Query, screen.Order, screen.ResultsFocused, screen.Selection,
			librarySortKeys(screen.Results.Books))
	}
	if g.Cursor {
		t.Error("cancel left cursor visible with results focused")
	}
	assertLibrarySortViewClosed(t, g, "cancel")
	assertLibrarySortNoCall(t, source, "cancel")

	// Reopening and applying the already-active order closes without requery.
	setLibrarySortViews(t, g)
	screen.SortMenu = &LibrarySortMenu{Selected: screen.Order}
	if err := terminalForTest(&r).closeLibrarySort(g, true); err != nil {
		t.Fatalf("apply active closeLibrarySort: %v", err)
	}
	if screen.SortMenu != nil || screen.Query != beforeQuery || screen.Order != beforeOrder ||
		screen.ResultsFocused != beforeFocused || screen.Selection != beforeSelection ||
		!reflect.DeepEqual(screen.Results.Books, beforeBooks) {
		t.Fatalf("active apply changed state: menu=%+v query=%q order=%d focused=%t selection=%+v books=%v",
			screen.SortMenu, screen.Query, screen.Order, screen.ResultsFocused, screen.Selection,
			librarySortKeys(screen.Results.Books))
	}
	assertLibrarySortViewClosed(t, g, "active apply")
	assertLibrarySortNoCall(t, source, "active apply")

	// Reopen, choose a new order and commit: the order changes and an immediate
	// request starts using the current book scope and query.
	setLibrarySortViews(t, g)
	g.Cursor = true
	screen.SortMenu = &LibrarySortMenu{Selected: library.BookOrderTitle}
	if err := terminalForTest(&r).closeLibrarySort(g, true); err != nil {
		t.Fatalf("commit closeLibrarySort: %v", err)
	}
	if screen.SortMenu != nil || screen.Order != library.BookOrderTitle {
		t.Fatalf("commit left menu=%+v order=%d, want closed and title order", screen.SortMenu, screen.Order)
	}
	if g.Cursor {
		t.Error("commit left cursor visible with results focused")
	}
	assertLibrarySortViewClosed(t, g, "commit")
	request := receiveLibraryScreenEvent(t, source.calls)
	if request.text != query || request.scope != library.BookScopeAll || request.order != library.BookOrderTitle || request.ctx == nil {
		t.Fatalf("commit request = text %q scope %d order %d ctx nil=%t, want %q all title with context",
			request.text, request.scope, request.order, request.ctx == nil, query)
	}
	if !screen.Pending {
		t.Error("commit request did not leave the screen pending")
	}
	screen.CancelSearch()
	finished := receiveLibraryScreenEvent(t, source.finished)
	if !errors.Is(request.ctx.Err(), context.Canceled) || !errors.Is(finished.ctx.Err(), context.Canceled) {
		t.Fatalf("canceled commit request context = %v, want context.Canceled", request.ctx.Err())
	}
	if screen.Pending {
		t.Error("canceled commit request left the screen pending")
	}

	t.Run("control-name-only rows remain selectable and sanitized", func(t *testing.T) {
		controls := []library.Entry{
			{
				ID:       library.EntryID{Source: "stub", Key: "control-1.fb2"},
				Metadata: book.Metadata{Title: "\x01\x02", Authors: []string{"\x03"}},
			},
			{
				ID:       library.EntryID{Source: "stub", Key: "control-2.fb2"},
				Metadata: book.Metadata{Title: "\x04\x05"},
			},
		}
		controlScreen := &LibrarySearchPresenter{
			Mode:      LibrarySearchAll,
			Results:   LibrarySearchResult{Books: controls},
			Selection: OpenList{Selected: 1},
		}
		if controlScreen.ResultCount() != len(controls) {
			t.Errorf("control-only result count = %d, want %d", controlScreen.ResultCount(), len(controls))
		}
		if entry, ok := controlScreen.SelectedBook(); !ok || entry.ID != controls[1].ID {
			t.Errorf("control-only selected book = %v (%t), want %v", entry.ID, ok, controls[1].ID)
		}
		controlGUI := newLibraryScreenGUI(t)
		if err := DrawLibraryResultsPane(controlGUI, libraryLoadingTheme(), controlScreen, 2, 4, 40, 10); err != nil {
			t.Fatalf("draw control-only rows: %v", err)
		}
		view, err := controlGUI.View(LibraryResultsView)
		if err != nil {
			t.Fatal(err)
		}
		rows := view.BufferLines()
		if len(rows) < len(controls) {
			t.Errorf("control-only rendered rows = %q, want at least %d rows", rows, len(controls))
		}
		rendered := strings.Join(rows, "\n")
		for _, control := range []string{"\x01", "\x02", "\x03", "\x04", "\x05"} {
			if strings.Contains(rendered, control) {
				t.Errorf("rendered control-only rows leaked %q: %q", control, rows)
			}
		}
	})
}

func newLibrarySortGUI(t *testing.T) *gocui.Gui {
	t.Helper()
	return newLibraryScreenGUI(t)
}

func TestTC04_LibrarySortHomeKeepsBookListFocus(t *testing.T) {
	source := newLibrarySortTestSource()
	books := []library.Entry{
		librarySortEntry("s-1.fb2", "Sierra song", "Sam"),
		librarySortEntry("s-2.fb2", "Samba story", "Sue"),
	}
	screen := &LibrarySearchPresenter{
		Source:         source.stub(),
		Mode:           LibrarySearchAll,
		Query:          "s",
		Order:          library.BookOrderAuthor,
		Results:        LibrarySearchResult{Books: books},
		Selection:      OpenList{Selected: 1, Top: 1},
		ResultsFocused: true,
	}
	defer screen.CancelSearch()
	r := AppPresenter{libraryScreen: screen}
	g := newLibrarySortGUI(t)
	if err := terminalForTest(&r).drawLibrarySearchPane(g, libraryLoadingTheme(), screen, 0, 0, 40); err != nil {
		t.Fatalf("draw search pane: %v", err)
	}
	view, err := g.View(LibrarySearchPane)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.SetCurrentView(LibrarySearchPane); err != nil {
		t.Fatal(err)
	}
	g.Cursor = false
	// gocui routes unbound non-editing keys to the editable view's editor.
	view.Editor.Edit(view, gocui.KeyHome, 0, gocui.ModNone)
	if !screen.ResultsFocused || screen.Query != "s" || screen.Selection != (OpenList{Selected: 1, Top: 1}) ||
		!reflect.DeepEqual(screen.Results.Books, books) || g.Cursor || screen.Pending {
		t.Fatalf("Home changed list focus: focused=%t query=%q selection=%+v books=%v cursor=%t pending=%t",
			screen.ResultsFocused, screen.Query, screen.Selection, librarySortKeys(screen.Results.Books), g.Cursor, screen.Pending)
	}
	// The next s must still open the sort menu instead of editing the query.
	if err := terminalForTest(&r).librarySortShortcut(nil); err != nil {
		t.Fatalf("sort shortcut after Home: %v", err)
	}
	if screen.SortMenu == nil || screen.SortMenu.Selected != library.BookOrderAuthor ||
		screen.Query != "s" || !screen.ResultsFocused {
		t.Fatalf("s after Home left menu=%+v query=%q focused=%t, want open author-default menu without query edit",
			screen.SortMenu, screen.Query, screen.ResultsFocused)
	}
	assertLibrarySortNoCall(t, source, "Home and s")
}

func TestTC04_LibrarySortCompactFooterHintsAtMinimumWidth(t *testing.T) {
	theme := libraryLoadingTheme()
	book := librarySortEntry("s-1.fb2", "Sierra song", "Sam")
	for _, tc := range []struct {
		name           string
		mode           LibrarySearchMode
		resultsFocused bool
		group          *LibraryGroupView
		books          []library.Entry
		pending        bool
		want           []string
		absent         []string
	}{
		{
			name:           "query focus advertises Down before Tab",
			mode:           LibrarySearchAll,
			resultsFocused: false,
			want:           []string{"Down List"},
			absent:         []string{"s Sort"},
		},
		{
			name:           "focused book list advertises s Sort",
			mode:           LibrarySearchAll,
			resultsFocused: true,
			want:           []string{"s Sort"},
			absent:         []string{"Down List"},
		},
		{
			name:           "focused group advertises s Sort",
			mode:           LibrarySearchAuthors,
			resultsFocused: true,
			group:          &LibraryGroupView{Name: "Second s"},
			want:           []string{"s Sort"},
			absent:         []string{"Down List"},
		},
		{
			name:           "pending focused book list omits s Sort",
			mode:           LibrarySearchAll,
			resultsFocused: true,
			pending:        true,
			absent:         []string{"s Sort", "Down List"},
		},
		{
			name:           "empty focused book list omits s Sort",
			mode:           LibrarySearchAll,
			resultsFocused: true,
			books:          []library.Entry{},
			absent:         []string{"s Sort", "Down List"},
		},
		{
			name:           "pending focused group omits s Sort",
			mode:           LibrarySearchAuthors,
			resultsFocused: true,
			group:          &LibraryGroupView{Name: "Second s"},
			pending:        true,
			absent:         []string{"s Sort", "Down List"},
		},
		{
			name:           "empty focused group omits s Sort",
			mode:           LibrarySearchAuthors,
			resultsFocused: true,
			group:          &LibraryGroupView{Name: "Second s"},
			books:          []library.Entry{},
			absent:         []string{"s Sort", "Down List"},
		},
		{
			name:   "author name list keeps unchanged hints",
			mode:   LibrarySearchAuthors,
			want:   []string{"Tab/Shift"},
			absent: []string{"s Sort", "Down List"},
		},
		{
			name:   "series name list keeps unchanged hints",
			mode:   LibrarySearchSeries,
			want:   []string{"Tab/Shift"},
			absent: []string{"s Sort", "Down List"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			books := tc.books
			if books == nil {
				books = []library.Entry{book}
			}
			screen := &LibrarySearchPresenter{
				Mode:           tc.mode,
				Query:          "s",
				Group:          tc.group,
				Results:        LibrarySearchResult{Books: books, Names: []string{"S Author"}},
				ResultsFocused: tc.resultsFocused,
				Pending:        tc.pending,
			}
			g := newLibrarySortGUI(t)
			if err := DrawLibraryResultsPane(g, theme, screen, 0, 0, LibraryScreenMinWidth, 4); err != nil {
				t.Fatalf("draw results pane at minimum width: %v", err)
			}
			frame, err := g.View(LibraryResultsView + "-frame")
			if err != nil {
				t.Fatalf("results frame at minimum width: %v", err)
			}
			rendered := strings.Join(frame.BufferLines(), "\n")
			for _, want := range tc.want {
				if !strings.Contains(rendered, want) {
					t.Errorf("minimum-width footer = %q, want hint %q", rendered, want)
				}
			}
			for _, absent := range tc.absent {
				if strings.Contains(rendered, absent) {
					t.Errorf("minimum-width footer = %q, unexpectedly contains %q", rendered, absent)
				}
			}
		})
	}
}

func TestTC04_LibrarySortRoomyFooterHintsNavigationForQueryFocus(t *testing.T) {
	theme := libraryLoadingTheme()
	book := librarySortEntry("s-1.fb2", "Sierra song", "Sam")
	for _, tc := range []struct {
		name string
		mode LibrarySearchMode
	}{
		{name: "all", mode: LibrarySearchAll},
		{name: "title", mode: LibrarySearchTitles},
	} {
		t.Run(tc.name, func(t *testing.T) {
			screen := &LibrarySearchPresenter{
				Mode:           tc.mode,
				Query:          "s",
				Results:        LibrarySearchResult{Books: []library.Entry{book}},
				ResultsFocused: false,
			}
			roomy := newLibrarySortGUI(t)
			const roomyWidth = 80
			if err := DrawLibraryResultsPane(roomy, theme, screen, 0, 0, roomyWidth, 4); err != nil {
				t.Fatalf("draw results pane at roomy width: %v", err)
			}
			frame, err := roomy.View(LibraryResultsView + "-frame")
			if err != nil {
				t.Fatalf("results frame at roomy width: %v", err)
			}
			rendered := strings.Join(frame.BufferLines(), "\n")
			for _, want := range []string{"Down List", "Up/Down", "Esc", "Enter"} {
				if !strings.Contains(rendered, want) {
					t.Errorf("roomy query footer = %q, want hint %q", rendered, want)
				}
			}

			compact := newLibrarySortGUI(t)
			if err := DrawLibraryResultsPane(compact, theme, screen, 0, 0, LibraryScreenMinWidth, 4); err != nil {
				t.Fatalf("draw results pane at compact width: %v", err)
			}
			compactFrame, err := compact.View(LibraryResultsView + "-frame")
			if err != nil {
				t.Fatalf("results frame at compact width: %v", err)
			}
			compactRendered := strings.Join(compactFrame.BufferLines(), "\n")
			down := strings.Index(compactRendered, "Down List")
			if down < 0 {
				t.Fatalf("compact query footer = %q, want Down List hint", compactRendered)
			}
			for _, other := range []string{"Up/Down", "Tab/Shift+Tab", "Esc", "Enter"} {
				if index := strings.Index(compactRendered, other); index >= 0 && index < down {
					t.Errorf("compact query footer = %q, want Down List before %q", compactRendered, other)
				}
			}
		})
	}
}

func TestTC05_LibrarySortRequestsSelectionAndNameModes(t *testing.T) {
	source := newLibrarySortTestSource()
	enqueue, callbacks := librarySortCallbacks()
	bookA := librarySortEntry("a.fb2", "S Alpha", "Author A")
	selectedBook := librarySortEntry("b.fb2", "S Beta", "Author B")
	bookC := librarySortEntry("c.fb2", "S Gamma", "Author C")
	screen := &LibrarySearchPresenter{
		Source:         source.stub(),
		Mode:           LibrarySearchAll,
		Query:          "s",
		Order:          LibraryDefaultOrder,
		Results:        LibrarySearchResult{Books: []library.Entry{bookA, selectedBook, bookC}},
		Selection:      OpenList{Selected: 1, Top: 1},
		ResultsFocused: true,
	}
	defer screen.CancelSearch()

	// Apply a changed order: it immediately requests the current scope/text
	// with the new order and keeps the selected EntryID when still present.
	screen.ApplySortOrder(library.BookOrderTitle, enqueue)
	if screen.Order != library.BookOrderTitle {
		t.Fatalf("order after apply = %d, want title", screen.Order)
	}
	first := receiveLibraryScreenEvent(t, source.calls)
	if first.text != "s" || first.scope != library.BookScopeAll || first.order != library.BookOrderTitle || first.ctx == nil {
		t.Fatalf("first sort call = %+v, want all/s/title with context", first)
	}
	if !screen.Pending {
		t.Fatal("changed sort order did not wait for its result")
	}
	source.replies <- librarySortReply{books: []library.Entry{bookC, selectedBook, bookA}}
	apply := receiveLibraryScreenEvent(t, callbacks)
	if !screen.Pending {
		t.Fatal("queued sorted result changed state before delivery")
	}
	apply()
	if screen.Pending || !slices.Equal(librarySortKeys(screen.Results.Books), []string{"c.fb2", "b.fb2", "a.fb2"}) {
		t.Fatalf("sorted results = %v pending=%t, want c,b,a completed", librarySortKeys(screen.Results.Books), screen.Pending)
	}
	if screen.Selection.Selected != 1 {
		t.Errorf("selection after present EntryID = %d, want 1", screen.Selection.Selected)
	}
	if entry, ok := screen.SelectedBook(); !ok || entry.ID != selectedBook.ID {
		t.Errorf("selected book after sort = %v (%t), want preserved %v", entry.ID, ok, selectedBook.ID)
	}

	// Reapplying the already-active order does not re-request or change state.
	beforeResults := slices.Clone(screen.Results.Books)
	beforeSelection := screen.Selection
	screen.ApplySortOrder(library.BookOrderTitle, enqueue)
	assertLibrarySortNoCall(t, source, "reapply active order")
	assertLibrarySortNoCallback(t, callbacks, "reapply active order")
	if screen.Order != library.BookOrderTitle || screen.Selection != beforeSelection ||
		!reflect.DeepEqual(screen.Results.Books, beforeResults) || screen.Pending {
		t.Fatalf("reapply changed state: order=%d selection=%+v results=%v pending=%t",
			screen.Order, screen.Selection, librarySortKeys(screen.Results.Books), screen.Pending)
	}

	// Applying another order with a list that omits the selected EntryID falls
	// back to the first row.
	screen.ApplySortOrder(library.BookOrderAuthor, enqueue)
	second := receiveLibraryScreenEvent(t, source.calls)
	if second.text != "s" || second.scope != library.BookScopeAll || second.order != library.BookOrderAuthor {
		t.Fatalf("second sort call = %+v, want all/s/author", second)
	}
	source.replies <- librarySortReply{books: []library.Entry{bookA, bookC}}
	receiveLibraryScreenEvent(t, callbacks)()
	if screen.Selection.Selected != 0 || !slices.Equal(librarySortKeys(screen.Results.Books), []string{"a.fb2", "c.fb2"}) {
		t.Fatalf("missing EntryID left selection=%d results=%v, want first row a,c",
			screen.Selection.Selected, librarySortKeys(screen.Results.Books))
	}
	if entry, ok := screen.SelectedBook(); !ok || entry.ID != bookA.ID {
		t.Fatalf("fallback selected book = %v (%t), want %v", entry.ID, ok, bookA.ID)
	}

	// An empty sorted result selects zero and yields no selectable book.
	screen.ApplySortOrder(library.BookOrderSeries, enqueue)
	third := receiveLibraryScreenEvent(t, source.calls)
	if third.order != library.BookOrderSeries || third.scope != library.BookScopeAll || third.text != "s" {
		t.Fatalf("third sort call = %+v, want all/s/series", third)
	}
	source.replies <- librarySortReply{}
	receiveLibraryScreenEvent(t, callbacks)()
	if screen.Selection.Selected != 0 {
		t.Errorf("empty result selection = %d, want 0", screen.Selection.Selected)
	}
	if entry, ok := screen.SelectedBook(); ok {
		t.Errorf("empty result selected unexpected book %v", entry.ID)
	}

	// A stale queued completion after another order change cannot win.
	screen.ApplySortOrder(library.BookOrderTitle, enqueue)
	oldCall := receiveLibraryScreenEvent(t, source.calls)
	if oldCall.order != library.BookOrderTitle {
		t.Fatalf("stale candidate call order = %d, want title", oldCall.order)
	}
	source.replies <- librarySortReply{books: []library.Entry{bookC, selectedBook}}
	oldApply := receiveLibraryScreenEvent(t, callbacks)
	screen.ApplySortOrder(library.BookOrderAuthor, enqueue)
	if !errors.Is(oldCall.ctx.Err(), context.Canceled) {
		t.Fatalf("replacement sort left old context err = %v, want context.Canceled", oldCall.ctx.Err())
	}
	newCall := receiveLibraryScreenEvent(t, source.calls)
	if newCall.order != library.BookOrderAuthor || newCall.text != "s" || newCall.scope != library.BookScopeAll || newCall.ctx == nil {
		t.Fatalf("replacement sort call = %+v, want all/s/author", newCall)
	}
	oldApply()
	if !screen.Pending || screen.Order != library.BookOrderAuthor || len(screen.Results.Books) != 0 {
		t.Fatalf("stale completion changed state: pending=%t order=%d books=%v",
			screen.Pending, screen.Order, librarySortKeys(screen.Results.Books))
	}
	source.replies <- librarySortReply{books: []library.Entry{bookC, bookA}}
	receiveLibraryScreenEvent(t, callbacks)()
	if screen.Pending || !slices.Equal(librarySortKeys(screen.Results.Books), []string{"c.fb2", "a.fb2"}) {
		t.Fatalf("latest sorted result = %v pending=%t, want c,a", librarySortKeys(screen.Results.Books), screen.Pending)
	}

	// A later normal query edit must not carry EntryID preservation. The old
	// selected book is present at a non-first index, so preserving it would be
	// visible.
	screen.ResultsFocused = false
	if !screen.Edit(0, 'x') || screen.Query != "sx" {
		t.Fatalf("query edit left query %q, want sx", screen.Query)
	}
	if screen.Selection != (OpenList{}) || len(screen.Results.Books) != 0 || screen.Pending {
		t.Fatalf("query edit left selection=%+v books=%v pending=%t", screen.Selection,
			librarySortKeys(screen.Results.Books), screen.Pending)
	}
	enqueue, callbacks = librarySortCallbacks()
	screen.RequestSearch(0, library.EntryID{}, enqueue)
	editCall := receiveLibraryScreenEvent(t, source.calls)
	if editCall.text != "sx" || editCall.scope != library.BookScopeAll || editCall.order != library.BookOrderAuthor || editCall.ctx == nil {
		t.Fatalf("edited query call = %+v, want all/sx/author", editCall)
	}
	source.replies <- librarySortReply{books: []library.Entry{bookA, selectedBook, bookC}}
	receiveLibraryScreenEvent(t, callbacks)()
	if screen.Selection.Selected != 0 {
		t.Errorf("query edit selected %d, want first row 0 instead of old book c", screen.Selection.Selected)
	}
	if entry, ok := screen.SelectedBook(); !ok || entry.ID != bookA.ID {
		t.Errorf("query edit selected book = %v (%t), want %v", entry.ID, ok, bookA.ID)
	}

	// Switching to Title mode passes BookScopeTitle and the captured order.
	screen.SwitchMode(-1)
	if screen.Mode != LibrarySearchTitles {
		t.Fatalf("switch from all left mode %v, want titles", screen.Mode)
	}
	enqueue, callbacks = librarySortCallbacks()
	screen.ScheduleSearch(enqueue)
	titleCall := receiveLibraryScreenEvent(t, source.calls)
	if titleCall.text != "sx" || titleCall.scope != library.BookScopeTitle || titleCall.order != library.BookOrderAuthor || titleCall.ctx == nil {
		t.Fatalf("title mode call = %+v, want title/sx/author", titleCall)
	}
	source.replies <- librarySortReply{books: []library.Entry{selectedBook}}
	receiveLibraryScreenEvent(t, callbacks)()
	if !slices.Equal(librarySortKeys(screen.Results.Books), []string{"b.fb2"}) {
		t.Fatalf("title mode results = %v, want b.fb2", librarySortKeys(screen.Results.Books))
	}

	// Name modes call their name search and preserve names order regardless of
	// the active book sort order.
	screen.SwitchMode(-1)
	if screen.Mode != LibrarySearchSeries {
		t.Fatalf("switch from titles left mode %v, want series", screen.Mode)
	}
	source.seriesNames = []string{"S Series Two", "S Series One"}
	enqueue, callbacks = librarySortCallbacks()
	screen.ScheduleSearch(enqueue)
	if query := receiveLibraryScreenEvent(t, source.seriesQueries); query != "sx" {
		t.Fatalf("series search query = %q, want sx", query)
	}
	receiveLibraryScreenEvent(t, callbacks)()
	if !slices.Equal(screen.Results.Names, source.seriesNames) || screen.Order != library.BookOrderAuthor {
		t.Fatalf("series names = %v order=%d, want source order unchanged and order author",
			screen.Results.Names, screen.Order)
	}
	assertLibrarySortNoCall(t, source, "series search")

	screen.SwitchMode(-1)
	if screen.Mode != LibrarySearchAuthors {
		t.Fatalf("switch from series left mode %v, want authors", screen.Mode)
	}
	source.authorNames = []string{"S Author Two", "S Author One"}
	enqueue, callbacks = librarySortCallbacks()
	screen.ScheduleSearch(enqueue)
	if query := receiveLibraryScreenEvent(t, source.authorQueries); query != "sx" {
		t.Fatalf("author search query = %q, want sx", query)
	}
	receiveLibraryScreenEvent(t, callbacks)()
	if !slices.Equal(screen.Results.Names, source.authorNames) || screen.Order != library.BookOrderAuthor {
		t.Fatalf("author names = %v order=%d, want source order unchanged and order author",
			screen.Results.Names, screen.Order)
	}
	assertLibrarySortNoCall(t, source, "author search")
}

func TestTC05_LibrarySortGroupsCancelAndReopen(t *testing.T) {
	t.Run("author group sorting and canceled return", func(t *testing.T) {
		source := newLibrarySortTestSource()
		enqueue, callbacks := librarySortCallbacks()
		nameList := []string{"First s", "Second s", "Third s"}
		parentSelection := OpenList{Selected: 1, Top: 1}
		bookA := librarySortEntry("g-a.fb2", "Group A", "Second s")
		selectedBook := librarySortEntry("g-b.fb2", "Group B", "Second s")
		bookC := librarySortEntry("g-c.fb2", "Group C", "Second s")
		screen := &LibrarySearchPresenter{
			Source:    source.stub(),
			Mode:      LibrarySearchAuthors,
			Query:     "s query",
			Order:     LibraryDefaultOrder,
			Results:   LibrarySearchResult{Names: nameList},
			Selection: parentSelection,
		}
		defer screen.CancelSearch()

		screen.OpenGroup(enqueue)
		openCall := receiveLibraryScreenEvent(t, source.calls)
		if openCall.text != "Second s" || openCall.scope != library.BookScopeAuthor ||
			openCall.order != library.BookOrderAuthor || openCall.ctx == nil {
			t.Fatalf("open group call = %+v, want author/Second s/author-default", openCall)
		}
		source.replies <- librarySortReply{books: []library.Entry{bookA, selectedBook, bookC}}
		receiveLibraryScreenEvent(t, callbacks)()
		if screen.Group == nil || screen.Group.Name != "Second s" || screen.Pending ||
			!slices.Equal(librarySortKeys(screen.Results.Books), []string{"g-a.fb2", "g-b.fb2", "g-c.fb2"}) {
			t.Fatalf("opened group = %+v pending=%t books=%v", screen.Group, screen.Pending,
				librarySortKeys(screen.Results.Books))
		}
		if screen.ResultsFocused || screen.Query != "" || screen.Mode != LibrarySearchAll ||
			screen.Group.Scope != library.BookScopeAuthor {
			t.Fatalf("open group state focused=%t query=%q mode=%v group=%+v, want field focus with empty query",
				screen.ResultsFocused, screen.Query, screen.Mode, screen.Group)
		}
		screen.Move(1)
		if screen.Selection.Selected != 1 {
			t.Fatalf("group selection = %d, want 1", screen.Selection.Selected)
		}

		// Sorting a group re-requests the exact group name, not the query, and
		// preserves a selected entry that remains in the group.
		screen.ApplySortOrder(library.BookOrderSeries, enqueue)
		sortCall := receiveLibraryScreenEvent(t, source.calls)
		if sortCall.text != "Second s" || sortCall.scope != library.BookScopeAuthor || sortCall.order != library.BookOrderSeries {
			t.Fatalf("group sort call = %+v, want author/Second s/series", sortCall)
		}
		source.replies <- librarySortReply{books: []library.Entry{bookC, bookA, selectedBook}}
		receiveLibraryScreenEvent(t, callbacks)()
		if screen.Group == nil || screen.Group.Name != "Second s" ||
			!slices.Equal(librarySortKeys(screen.Results.Books), []string{"g-c.fb2", "g-a.fb2", "g-b.fb2"}) ||
			screen.Selection.Selected != 2 {
			t.Fatalf("sorted group = %+v selection=%d books=%v", screen.Group, screen.Selection.Selected,
				librarySortKeys(screen.Results.Books))
		}
		if entry, ok := screen.SelectedBook(); !ok || entry.ID != selectedBook.ID {
			t.Fatalf("group selected book = %v (%t), want %v", entry.ID, ok, selectedBook.ID)
		}

		// A queued sorted completion cannot overwrite the restored name list
		// after closing the group, and the group's local sort order does not
		// overwrite the saved parent order.
		screen.ApplySortOrder(library.BookOrderTitle, enqueue)
		staleCall := receiveLibraryScreenEvent(t, source.calls)
		source.replies <- librarySortReply{books: []library.Entry{selectedBook}}
		staleApply := receiveLibraryScreenEvent(t, callbacks)
		if !screen.CloseGroup() {
			t.Fatal("closeGroup returned false with open group")
		}
		if !errors.Is(staleCall.ctx.Err(), context.Canceled) {
			t.Fatalf("closing group left sorted request err = %v, want context.Canceled", staleCall.ctx.Err())
		}
		if screen.Group != nil || screen.Selection != parentSelection || screen.Pending ||
			!slices.Equal(screen.Results.Names, nameList) || len(screen.Results.Books) != 0 ||
			screen.Order != library.BookOrderAuthor || screen.Query != "s query" {
			t.Fatalf("closeGroup state group=%+v selection=%+v pending=%t names=%v books=%v order=%d query=%q",
				screen.Group, screen.Selection, screen.Pending, screen.Results.Names,
				librarySortKeys(screen.Results.Books), screen.Order, screen.Query)
		}
		if screen.ResultsFocused {
			t.Error("closed group kept book-list logical focus")
		}
		staleApply()
		if screen.Group != nil || screen.Selection != parentSelection ||
			!slices.Equal(screen.Results.Names, nameList) || len(screen.Results.Books) != 0 ||
			screen.Order != library.BookOrderAuthor {
			t.Fatalf("stale group completion changed restored names: group=%+v selection=%+v names=%v books=%v order=%d",
				screen.Group, screen.Selection, screen.Results.Names, librarySortKeys(screen.Results.Books), screen.Order)
		}

		// Reopening a group inherits the restored parent order, not the group's
		// discarded local sort.
		enqueue, callbacks = librarySortCallbacks()
		screen.OpenGroup(enqueue)
		reopenCall := receiveLibraryScreenEvent(t, source.calls)
		if reopenCall.text != "Second s" || reopenCall.scope != library.BookScopeAuthor ||
			reopenCall.order != library.BookOrderAuthor || reopenCall.ctx == nil {
			t.Fatalf("reopened group call = %+v, want author/Second s/author", reopenCall)
		}
		source.replies <- librarySortReply{books: []library.Entry{selectedBook}}
		receiveLibraryScreenEvent(t, callbacks)()
		if screen.Group == nil || screen.Group.Name != "Second s" ||
			!slices.Equal(librarySortKeys(screen.Results.Books), []string{"g-b.fb2"}) {
			t.Fatalf("reopened group = %+v books=%v", screen.Group, librarySortKeys(screen.Results.Books))
		}
	})

	t.Run("series group scope and close/reopen default", func(t *testing.T) {
		source := newLibrarySortTestSource()
		enqueue, callbacks := librarySortCallbacks()
		screen := &LibrarySearchPresenter{
			Source:    source.stub(),
			Mode:      LibrarySearchSeries,
			Query:     "s series",
			Order:     library.BookOrderTitle,
			Results:   LibrarySearchResult{Names: []string{"Target s"}},
			Selection: OpenList{Selected: 0},
		}
		defer screen.CancelSearch()

		screen.OpenGroup(enqueue)
		openCall := receiveLibraryScreenEvent(t, source.calls)
		if openCall.text != "Target s" || openCall.scope != library.BookScopeSeries || openCall.order != library.BookOrderTitle {
			t.Fatalf("series group open call = %+v, want series/Target s/title", openCall)
		}
		source.replies <- librarySortReply{books: []library.Entry{librarySortEntry("s-1.fb2", "S One", "Author")}}
		receiveLibraryScreenEvent(t, callbacks)()
		screen.ApplySortOrder(library.BookOrderSeries, enqueue)
		sortCall := receiveLibraryScreenEvent(t, source.calls)
		if sortCall.text != "Target s" || sortCall.scope != library.BookScopeSeries || sortCall.order != library.BookOrderSeries {
			t.Fatalf("series group sort call = %+v, want series/Target s/series", sortCall)
		}
		source.replies <- librarySortReply{books: []library.Entry{librarySortEntry("s-1.fb2", "S One", "Author")}}
		receiveLibraryScreenEvent(t, callbacks)()

		// Closing the library screen cancels pending group work and a reopened
		// screen starts with the default order.
		enqueue, _ = librarySortCallbacks()
		screen.ApplySortOrder(library.BookOrderAuthor, enqueue)
		pendingCall := receiveLibraryScreenEvent(t, source.calls)
		r := AppPresenter{
			libraryScreen: screen,
			opener: bookDialog{BookLibrariesPresenter: LibrariesPresenter{Libraries: []library.RegistryEntry{{
				Name: "Lib",
				Path: t.TempDir(),
			}}, LibrariesList: OpenList{Selected: 0}},
				Active:      true,
				Destination: LibraryDialog,
			},
		}
		if err := terminalForTest(&r).closeLibraryScreen(nil); err != nil {
			t.Fatalf("closeLibraryScreen: %v", err)
		}
		if r.libraryScreen != nil || screen.Pending || !errors.Is(pendingCall.ctx.Err(), context.Canceled) {
			t.Fatalf("close screen left reader=%+v pending=%t ctxErr=%v", r.libraryScreen, screen.Pending, pendingCall.ctx.Err())
		}
		if err := terminalForTest(&r).openLibraryScreen(nil); err != nil {
			t.Fatalf("reopen library screen: %v", err)
		}
		reopened := r.libraryScreen
		if reopened == nil || reopened == screen {
			t.Fatalf("reopened screen = %+v, want fresh screen", reopened)
		}
		defer reopened.CancelSearch()
		defer reopened.CancelIndex()
		if reopened.Order != library.BookOrderAuthor || reopened.ResultsFocused || reopened.SortMenu != nil ||
			reopened.Query != "" || reopened.Mode != LibrarySearchAll ||
			len(reopened.Results.Books) != 0 || len(reopened.Results.Names) != 0 {
			t.Fatalf("reopened screen = %+v, want empty author-order state", reopened)
		}
		if reopened.Entry.Name != "Lib" {
			t.Errorf("reopened entry = %+v, want Lib", reopened.Entry)
		}
	})
}

func TestTC06_LibrarySortDefaultsAuthorAndKeepsActiveOrder(t *testing.T) {
	if LibraryDefaultOrder != library.BookOrderAuthor {
		t.Fatalf("libraryDefaultOrder = %d, want BookOrderAuthor", LibraryDefaultOrder)
	}
	root := t.TempDir()
	writeLibrarySortFixture(t, root)
	entry := library.RegistryEntry{Name: "Fixture", Path: root}
	r := AppPresenter{opener: bookDialog{BookLibrariesPresenter: LibrariesPresenter{Libraries: []library.RegistryEntry{entry}, LibrariesList: OpenList{}},
		Active:      true,
		Destination: LibraryDialog,
	}}
	if err := terminalForTest(&r).openLibraryScreen(nil); err != nil {
		t.Fatalf("openLibraryScreen: %v", err)
	}
	screen := r.libraryScreen
	if screen == nil {
		t.Fatal("openLibraryScreen did not create a screen")
	}
	defer screen.CancelSearch()
	if screen.Order != library.BookOrderAuthor {
		t.Fatalf("fresh screen order = %d, want BookOrderAuthor", screen.Order)
	}
	dir, ok := screen.Source.(*library.Directory)
	if !ok {
		t.Fatalf("fresh screen source = %T, want *library.Directory", screen.Source)
	}

	ctx := context.Background()
	relevance, err := dir.Search(ctx, librarySortFixtureQuery)
	if err != nil {
		t.Fatalf("Go API Search: %v", err)
	}
	if len(relevance) != library.SearchResultLimit {
		t.Fatalf("Go API relevance result count = %d, want %d", len(relevance), library.SearchResultLimit)
	}
	if status := dir.Status(); status.BookCount <= library.SearchResultLimit {
		t.Fatalf("fixture has %d books, want more matches than the %d result limit", status.BookCount, library.SearchResultLimit)
	}
	if slices.Contains(librarySortKeys(relevance), librarySortLateKey()) {
		t.Fatal("Go API relevance results unexpectedly include the late author-first book")
	}

	recorder := &librarySortRecordingSource{LibraryScreenSource: screen.Source}
	screen.Source = recorder
	enqueue, callbacks := librarySortCallbacks()
	for _, ch := range librarySortFixtureQuery {
		if !screen.Edit(0, ch) {
			t.Fatalf("editor rejected %q", ch)
		}
	}
	screen.ScheduleSearch(enqueue)
	apply := receiveLibraryScreenEvent(t, callbacks)
	if !screen.Pending || len(screen.Results.Books) != 0 || screen.SortMenu != nil {
		t.Fatalf("first query before callback: pending=%t books=%v menu=%+v",
			screen.Pending, librarySortKeys(screen.Results.Books), screen.SortMenu)
	}
	apply()
	calls := recorder.list()
	if len(calls) != 1 {
		t.Fatalf("first query calls = %d, want 1", len(calls))
	}
	firstCall := calls[0]
	if firstCall.text != librarySortFixtureQuery || firstCall.scope != library.BookScopeAll ||
		firstCall.order != library.BookOrderAuthor || firstCall.ctx == nil {
		t.Fatalf("first query call = %+v, want all/sort/author with context", firstCall)
	}
	authorKeys := librarySortAuthorKeys()
	if !slices.Equal(librarySortKeys(screen.Results.Books), authorKeys) {
		t.Fatalf("first query author keys = %v, want %v", librarySortKeys(screen.Results.Books), authorKeys)
	}
	if screen.SortMenu != nil || screen.ResultsFocused || screen.Pending {
		t.Fatalf("first query changed focus/menu: focused=%t menu=%+v pending=%t",
			screen.ResultsFocused, screen.SortMenu, screen.Pending)
	}
	selected, ok := screen.SelectedBook()
	if !ok || selected.ID.Key != librarySortLateKey() {
		t.Fatalf("first selected book = %v (%t), want late author-first %q", selected.ID, ok, librarySortLateKey())
	}
	if got, want := LibraryResultLabel(selected), "Aaa Late. Mmm Series. Книга sorting"; got != want {
		t.Errorf("foreign-language label = %q, want unchanged %q", got, want)
	}

	// Opening the menu initializes from the active order and clamps at both ends.
	screen.ResultsFocused = true
	r.libraryScreen = screen
	if err := terminalForTest(&r).librarySortShortcut(nil); err != nil {
		t.Fatalf("open sort menu: %v", err)
	}
	if screen.SortMenu == nil || screen.SortMenu.Selected != library.BookOrderAuthor {
		t.Fatalf("opened menu = %+v, want Author selected", screen.SortMenu)
	}
	screen.MoveSort(-4)
	if screen.SortMenu == nil || screen.SortMenu.Selected != library.BookOrderAuthor {
		t.Fatalf("Up clamp left menu = %+v, want Author", screen.SortMenu)
	}
	screen.MoveSort(1)
	if screen.SortMenu == nil || screen.SortMenu.Selected != library.BookOrderSeries {
		t.Fatalf("Down from Author left menu = %+v, want Series", screen.SortMenu)
	}
	screen.MoveSort(4)
	if screen.SortMenu == nil || screen.SortMenu.Selected != library.BookOrderTitle {
		t.Fatalf("Down clamp left menu = %+v, want Title", screen.SortMenu)
	}
	screen.MoveSort(1)
	if screen.SortMenu == nil || screen.SortMenu.Selected != library.BookOrderTitle {
		t.Fatalf("Down past Title left menu = %+v, want Title", screen.SortMenu)
	}
	beforeCancel := len(recorder.list())
	if err := terminalForTest(&r).closeLibrarySort(nil, false); err != nil {
		t.Fatalf("cancel sort menu: %v", err)
	}
	if screen.SortMenu != nil || len(recorder.list()) != beforeCancel ||
		!slices.Equal(librarySortKeys(screen.Results.Books), authorKeys) {
		t.Fatalf("cancel changed state: menu=%+v calls=%d books=%v",
			screen.SortMenu, len(recorder.list()), librarySortKeys(screen.Results.Books))
	}

	// Switching order changes the top-level result list and preserves selection.
	screen.ResultsFocused = true
	enqueue, callbacks = librarySortCallbacks()
	screen.ApplySortOrder(library.BookOrderSeries, enqueue)
	apply = receiveLibraryScreenEvent(t, callbacks)
	if !screen.Pending || screen.Order != library.BookOrderSeries {
		t.Fatalf("series switch pending=%t order=%d, want pending Series", screen.Pending, screen.Order)
	}
	apply()
	calls = recorder.list()
	last := calls[len(calls)-1]
	if last.text != librarySortFixtureQuery || last.scope != library.BookScopeAll ||
		last.order != library.BookOrderSeries || last.ctx == nil {
		t.Fatalf("series query call = %+v, want all/sort/series", last)
	}
	seriesKeys := librarySortSeriesKeys()
	if !slices.Equal(librarySortKeys(screen.Results.Books), seriesKeys) {
		t.Fatalf("series keys = %v, want %v", librarySortKeys(screen.Results.Books), seriesKeys)
	}
	if entry, ok := screen.SelectedBook(); !ok || entry.ID.Key != librarySortLateKey() {
		t.Fatalf("series switch selection = %v (%t), want preserved %q", entry.ID, ok, librarySortLateKey())
	}

	// Author search and group requests carry the active order.
	enqueue, callbacks = librarySortCallbacks()
	if err := r.libraryInput(NextLibraryTab, 0, enqueue); err != nil {
		t.Fatal(err)
	}
	screen = r.libraryScreen
	if screen.Mode != LibrarySearchAuthors {
		t.Fatalf("switch mode = %v, want authors", screen.Mode)
	}
	namesApply := receiveLibraryScreenEvent(t, callbacks)
	namesApply()
	if screen.Pending || screen.Mode != LibrarySearchAuthors {
		t.Fatalf("author search state pending=%t mode=%v", screen.Pending, screen.Mode)
	}
	authorIndex := slices.Index(screen.Results.Names, "Sort Author 000")
	if authorIndex < 0 {
		t.Fatalf("author results = %v, want Sort Author 000", screen.Results.Names)
	}
	screen.Selection = OpenList{Selected: authorIndex}
	enqueue, callbacks = librarySortCallbacks()
	r.selectLibraryResult(enqueue)
	screen = r.libraryScreen
	groupApply := receiveLibraryScreenEvent(t, callbacks)
	if !screen.Pending || screen.Group == nil || screen.Group.Name != "Sort Author 000" {
		t.Fatalf("group start pending=%t group=%+v", screen.Pending, screen.Group)
	}
	groupApply()
	calls = recorder.list()
	last = calls[len(calls)-1]
	if last.text != "Sort Author 000" || last.scope != library.BookScopeAuthor ||
		last.order != library.BookOrderSeries || last.ctx == nil {
		t.Fatalf("group lookup call = %+v, want author/Sort Author 000/series", last)
	}
	groupSeriesKeys := []string{librarySortExactKey(1), librarySortExactKey(0)}
	if !slices.Equal(librarySortKeys(screen.Results.Books), groupSeriesKeys) {
		t.Fatalf("group series keys = %v, want %v", librarySortKeys(screen.Results.Books), groupSeriesKeys)
	}
	if entry, ok := screen.SelectedBook(); !ok || entry.ID.Key != librarySortExactKey(1) {
		t.Fatalf("group first selection = %v (%t), want %q", entry.ID, ok, librarySortExactKey(1))
	}

	enqueue, callbacks = librarySortCallbacks()
	screen.ApplySortOrder(library.BookOrderTitle, enqueue)
	groupTitleApply := receiveLibraryScreenEvent(t, callbacks)
	groupTitleApply()
	calls = recorder.list()
	last = calls[len(calls)-1]
	if last.text != "Sort Author 000" || last.scope != library.BookScopeAuthor ||
		last.order != library.BookOrderTitle || last.ctx == nil {
		t.Fatalf("group title lookup call = %+v, want author/Sort Author 000/title", last)
	}
	groupTitleKeys := []string{librarySortExactKey(0), librarySortExactKey(1)}
	if !slices.Equal(librarySortKeys(screen.Results.Books), groupTitleKeys) {
		t.Fatalf("group title keys = %v, want %v", librarySortKeys(screen.Results.Books), groupTitleKeys)
	}
	if entry, ok := screen.SelectedBook(); !ok || entry.ID.Key != librarySortExactKey(1) {
		t.Fatalf("group title selection = %v (%t), want preserved %q", entry.ID, ok, librarySortExactKey(1))
	}
	if screen.Selection.Selected != 1 {
		t.Errorf("group title selection index = %d, want 1", screen.Selection.Selected)
	}

	// Closing and reopening the library screen returns to Author order.
	if err := terminalForTest(&r).closeLibraryScreen(nil); err != nil {
		t.Fatalf("closeLibraryScreen: %v", err)
	}
	if r.libraryScreen != nil {
		t.Fatalf("closed library screen = %+v, want nil", r.libraryScreen)
	}
	if err := terminalForTest(&r).openLibraryScreen(nil); err != nil {
		t.Fatalf("reopen library screen: %v", err)
	}
	reopened := r.libraryScreen
	if reopened == nil || reopened == screen {
		t.Fatalf("reopened screen = %+v, want fresh screen", reopened)
	}
	defer reopened.CancelSearch()
	if reopened.Order != library.BookOrderAuthor || reopened.Query != "" ||
		reopened.Mode != LibrarySearchAll || reopened.ResultsFocused || reopened.SortMenu != nil ||
		len(reopened.Results.Books) != 0 || len(reopened.Results.Names) != 0 {
		t.Fatalf("reopened screen = %+v, want fresh author-order empty state", reopened)
	}
}

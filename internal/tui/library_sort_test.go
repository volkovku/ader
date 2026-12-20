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
	libraryScreenSource
	mu    sync.Mutex
	calls []librarySortRequest
}

func (s *librarySortRecordingSource) FindBooks(ctx context.Context, text string, scope library.BookScope, order library.BookOrder) ([]library.Entry, int, error) {
	s.mu.Lock()
	s.calls = append(s.calls, librarySortRequest{ctx: ctx, text: text, scope: scope, order: order})
	s.mu.Unlock()
	return s.libraryScreenSource.FindBooks(ctx, text, scope, order)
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
		{librarySearchView, 0, 0, 21, 4},
		{libraryResultsView, 0, 4, 21, 11},
		{librarySortView, 2, 2, 22, 9},
		{librarySortView + "-frame", 1, 1, 23, 10},
	} {
		if _, err := g.SetView(view.name, view.x0, view.y0, view.x1, view.y1); err != nil && err != gocui.ErrUnknownView {
			t.Fatalf("create %s view: %v", view.name, err)
		}
	}
	if _, err := g.SetCurrentView(librarySortView); err != nil {
		t.Fatal(err)
	}
	g.Cursor = false
}

func assertLibrarySortViewClosed(t *testing.T, g *gocui.Gui, label string) {
	t.Helper()
	current := g.CurrentView()
	if current == nil || current.Name() != librarySearchView {
		t.Fatalf("%s: current view = %v, want %s", label, current, librarySearchView)
	}
	for _, name := range []string{librarySortView, librarySortView + "-frame"} {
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
	screen := &libraryScreen{
		source:  source.stub(),
		mode:    librarySearchAll,
		query:   "",
		order:   library.BookOrderSeries,
		results: librarySearchResult{books: books},
		selection: openList{
			selected: 1,
			top:      1,
		},
	}
	defer screen.cancelSearch()

	// Typing s in the query is literal input, not a sort shortcut.
	if !screen.edit(0, 's') || screen.query != query {
		t.Fatalf("query edit left query %q, want %q", screen.query, query)
	}
	if screen.order != library.BookOrderSeries || screen.resultsFocused || screen.sortMenu != nil {
		t.Fatalf("query edit changed sort/focus state: order=%d resultsFocused=%t menu=%+v",
			screen.order, screen.resultsFocused, screen.sortMenu)
	}
	screen.results = librarySearchResult{books: books}
	screen.selection = openList{selected: 1, top: 1}
	screen.resultsFocused = true

	if entry, ok := screen.selectedBook(); !ok || entry.ID.Key != "s-2.fb2" {
		t.Fatalf("selected book = %v (%t), want s-2.fb2 in populated list", entry.ID, ok)
	}
	screen.move(1)
	screen.move(-10)
	if entry, ok := screen.selectedBook(); !ok || entry.ID.Key != "s-1.fb2" {
		t.Fatalf("list focus clamping selected %v (%t), want s-1.fb2", entry.ID, ok)
	}
	screen.selection = openList{selected: 1, top: 1}

	// While the modal owns focus, global reader shortcuts must not edit the
	// underlying query, open help, or trigger reader/narration actions.
	screen.sortMenu = &librarySortMenu{selected: library.BookOrderTitle}
	beforeBooks := slices.Clone(screen.results.books)
	beforeSelection := screen.selection
	r := reader{libraryScreen: screen}
	readerRan := false
	for _, handler := range []struct {
		name string
		run  func() error
	}{
		{"reader key o", func() error {
			return r.readerKey('o', func(*gocui.Gui, *gocui.View) error {
				readerRan = true
				return nil
			})(nil, nil)
		}},
		{"reader key s", func() error {
			return r.readerKey('s', func(*gocui.Gui, *gocui.View) error {
				readerRan = true
				return nil
			})(nil, nil)
		}},
		{"help", func() error { return r.toggleHelp(nil, nil) }},
		{"narration space", func() error { return r.toggleNarrationPause(nil, nil) }},
	} {
		if err := handler.run(); err != nil {
			t.Fatalf("modal %s handler: %v", handler.name, err)
		}
		if screen.query != query || screen.order != library.BookOrderSeries || screen.resultsFocused != true ||
			screen.sortMenu == nil || !reflect.DeepEqual(screen.results.books, beforeBooks) || screen.selection != beforeSelection ||
			readerRan || r.helpOpen {
			t.Fatalf("modal %s leaked: query=%q order=%d focused=%t menu=%+v selection=%+v readerRan=%t help=%t",
				handler.name, screen.query, screen.order, screen.resultsFocused, screen.sortMenu,
				screen.selection, readerRan, r.helpOpen)
		}
	}

	// Cancel ignores the highlighted option and restores focus without requery.
	g := newLibrarySortGUI(t)
	setLibrarySortViews(t, g)
	beforeQuery, beforeOrder := screen.query, screen.order
	beforeFocused := screen.resultsFocused
	beforeSelection = screen.selection
	beforeBooks = slices.Clone(screen.results.books)
	if err := r.closeLibrarySort(g, false); err != nil {
		t.Fatalf("cancel closeLibrarySort: %v", err)
	}
	if screen.sortMenu != nil || screen.query != beforeQuery || screen.order != beforeOrder ||
		screen.resultsFocused != beforeFocused || screen.selection != beforeSelection ||
		!reflect.DeepEqual(screen.results.books, beforeBooks) {
		t.Fatalf("cancel changed state: menu=%+v query=%q order=%d focused=%t selection=%+v books=%v",
			screen.sortMenu, screen.query, screen.order, screen.resultsFocused, screen.selection,
			librarySortKeys(screen.results.books))
	}
	if g.Cursor {
		t.Error("cancel left cursor visible with results focused")
	}
	assertLibrarySortViewClosed(t, g, "cancel")
	assertLibrarySortNoCall(t, source, "cancel")

	// Reopening and applying the already-active order closes without requery.
	setLibrarySortViews(t, g)
	screen.sortMenu = &librarySortMenu{selected: screen.order}
	if err := r.closeLibrarySort(g, true); err != nil {
		t.Fatalf("apply active closeLibrarySort: %v", err)
	}
	if screen.sortMenu != nil || screen.query != beforeQuery || screen.order != beforeOrder ||
		screen.resultsFocused != beforeFocused || screen.selection != beforeSelection ||
		!reflect.DeepEqual(screen.results.books, beforeBooks) {
		t.Fatalf("active apply changed state: menu=%+v query=%q order=%d focused=%t selection=%+v books=%v",
			screen.sortMenu, screen.query, screen.order, screen.resultsFocused, screen.selection,
			librarySortKeys(screen.results.books))
	}
	assertLibrarySortViewClosed(t, g, "active apply")
	assertLibrarySortNoCall(t, source, "active apply")

	// Reopen, choose a new order and commit: the order changes and an immediate
	// request starts using the current book scope and query.
	setLibrarySortViews(t, g)
	g.Cursor = true
	screen.sortMenu = &librarySortMenu{selected: library.BookOrderTitle}
	if err := r.closeLibrarySort(g, true); err != nil {
		t.Fatalf("commit closeLibrarySort: %v", err)
	}
	if screen.sortMenu != nil || screen.order != library.BookOrderTitle {
		t.Fatalf("commit left menu=%+v order=%d, want closed and title order", screen.sortMenu, screen.order)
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
	if !screen.pending {
		t.Error("commit request did not leave the screen pending")
	}
	screen.cancelSearch()
	finished := receiveLibraryScreenEvent(t, source.finished)
	if !errors.Is(request.ctx.Err(), context.Canceled) || !errors.Is(finished.ctx.Err(), context.Canceled) {
		t.Fatalf("canceled commit request context = %v, want context.Canceled", request.ctx.Err())
	}
	if screen.pending {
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
		controlScreen := &libraryScreen{
			mode:      librarySearchAll,
			results:   librarySearchResult{books: controls},
			selection: openList{selected: 1},
		}
		if controlScreen.resultCount() != len(controls) {
			t.Errorf("control-only result count = %d, want %d", controlScreen.resultCount(), len(controls))
		}
		if entry, ok := controlScreen.selectedBook(); !ok || entry.ID != controls[1].ID {
			t.Errorf("control-only selected book = %v (%t), want %v", entry.ID, ok, controls[1].ID)
		}
		controlGUI := newLibraryScreenGUI(t)
		if err := drawLibraryResultsPane(controlGUI, libraryLoadingTheme(), controlScreen, 2, 4, 40, 10); err != nil {
			t.Fatalf("draw control-only rows: %v", err)
		}
		view, err := controlGUI.View(libraryResultsView)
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
	screen := &libraryScreen{
		source:         source.stub(),
		mode:           librarySearchAll,
		query:          "s",
		order:          library.BookOrderAuthor,
		results:        librarySearchResult{books: books},
		selection:      openList{selected: 1, top: 1},
		resultsFocused: true,
	}
	defer screen.cancelSearch()
	r := reader{libraryScreen: screen}
	g := newLibrarySortGUI(t)
	if err := r.drawLibrarySearchPane(g, libraryLoadingTheme(), screen, 0, 0, 40); err != nil {
		t.Fatalf("draw search pane: %v", err)
	}
	view, err := g.View(librarySearchView)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.SetCurrentView(librarySearchView); err != nil {
		t.Fatal(err)
	}
	g.Cursor = false
	// gocui routes unbound non-editing keys to the editable view's editor.
	view.Editor.Edit(view, gocui.KeyHome, 0, gocui.ModNone)
	if !screen.resultsFocused || screen.query != "s" || screen.selection != (openList{selected: 1, top: 1}) ||
		!reflect.DeepEqual(screen.results.books, books) || g.Cursor || screen.pending {
		t.Fatalf("Home changed list focus: focused=%t query=%q selection=%+v books=%v cursor=%t pending=%t",
			screen.resultsFocused, screen.query, screen.selection, librarySortKeys(screen.results.books), g.Cursor, screen.pending)
	}
	// The next s must still open the sort menu instead of editing the query.
	if err := r.librarySortShortcut(nil); err != nil {
		t.Fatalf("sort shortcut after Home: %v", err)
	}
	if screen.sortMenu == nil || screen.sortMenu.selected != library.BookOrderAuthor ||
		screen.query != "s" || !screen.resultsFocused {
		t.Fatalf("s after Home left menu=%+v query=%q focused=%t, want open author-default menu without query edit",
			screen.sortMenu, screen.query, screen.resultsFocused)
	}
	assertLibrarySortNoCall(t, source, "Home and s")
}

func TestTC04_LibrarySortCompactFooterHintsAtMinimumWidth(t *testing.T) {
	theme := libraryLoadingTheme()
	book := librarySortEntry("s-1.fb2", "Sierra song", "Sam")
	for _, tc := range []struct {
		name           string
		mode           librarySearchMode
		resultsFocused bool
		group          *libraryGroupView
		books          []library.Entry
		pending        bool
		want           []string
		absent         []string
	}{
		{
			name:           "query focus advertises Down before Tab",
			mode:           librarySearchAll,
			resultsFocused: false,
			want:           []string{"Down List"},
			absent:         []string{"s Sort"},
		},
		{
			name:           "focused book list advertises s Sort",
			mode:           librarySearchAll,
			resultsFocused: true,
			want:           []string{"s Sort"},
			absent:         []string{"Down List"},
		},
		{
			name:           "focused group advertises s Sort",
			mode:           librarySearchAuthors,
			resultsFocused: true,
			group:          &libraryGroupView{name: "Second s"},
			want:           []string{"s Sort"},
			absent:         []string{"Down List"},
		},
		{
			name:           "pending focused book list omits s Sort",
			mode:           librarySearchAll,
			resultsFocused: true,
			pending:        true,
			absent:         []string{"s Sort", "Down List"},
		},
		{
			name:           "empty focused book list omits s Sort",
			mode:           librarySearchAll,
			resultsFocused: true,
			books:          []library.Entry{},
			absent:         []string{"s Sort", "Down List"},
		},
		{
			name:           "pending focused group omits s Sort",
			mode:           librarySearchAuthors,
			resultsFocused: true,
			group:          &libraryGroupView{name: "Second s"},
			pending:        true,
			absent:         []string{"s Sort", "Down List"},
		},
		{
			name:           "empty focused group omits s Sort",
			mode:           librarySearchAuthors,
			resultsFocused: true,
			group:          &libraryGroupView{name: "Second s"},
			books:          []library.Entry{},
			absent:         []string{"s Sort", "Down List"},
		},
		{
			name:   "author name list keeps unchanged hints",
			mode:   librarySearchAuthors,
			want:   []string{"Tab/Shift"},
			absent: []string{"s Sort", "Down List"},
		},
		{
			name:   "series name list keeps unchanged hints",
			mode:   librarySearchSeries,
			want:   []string{"Tab/Shift"},
			absent: []string{"s Sort", "Down List"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			books := tc.books
			if books == nil {
				books = []library.Entry{book}
			}
			screen := &libraryScreen{
				mode:           tc.mode,
				query:          "s",
				group:          tc.group,
				results:        librarySearchResult{books: books, names: []string{"S Author"}},
				resultsFocused: tc.resultsFocused,
				pending:        tc.pending,
			}
			g := newLibrarySortGUI(t)
			if err := drawLibraryResultsPane(g, theme, screen, 0, 0, libraryScreenMinWidth, 4); err != nil {
				t.Fatalf("draw results pane at minimum width: %v", err)
			}
			frame, err := g.View(libraryResultsView + "-frame")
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
		mode librarySearchMode
	}{
		{name: "all", mode: librarySearchAll},
		{name: "title", mode: librarySearchTitles},
	} {
		t.Run(tc.name, func(t *testing.T) {
			screen := &libraryScreen{
				mode:           tc.mode,
				query:          "s",
				results:        librarySearchResult{books: []library.Entry{book}},
				resultsFocused: false,
			}
			roomy := newLibrarySortGUI(t)
			const roomyWidth = 80
			if err := drawLibraryResultsPane(roomy, theme, screen, 0, 0, roomyWidth, 4); err != nil {
				t.Fatalf("draw results pane at roomy width: %v", err)
			}
			frame, err := roomy.View(libraryResultsView + "-frame")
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
			if err := drawLibraryResultsPane(compact, theme, screen, 0, 0, libraryScreenMinWidth, 4); err != nil {
				t.Fatalf("draw results pane at compact width: %v", err)
			}
			compactFrame, err := compact.View(libraryResultsView + "-frame")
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
	screen := &libraryScreen{
		source:         source.stub(),
		mode:           librarySearchAll,
		query:          "s",
		order:          libraryDefaultOrder,
		results:        librarySearchResult{books: []library.Entry{bookA, selectedBook, bookC}},
		selection:      openList{selected: 1, top: 1},
		resultsFocused: true,
	}
	defer screen.cancelSearch()

	// Apply a changed order: it immediately requests the current scope/text
	// with the new order and keeps the selected EntryID when still present.
	screen.applySortOrder(library.BookOrderTitle, enqueue)
	if screen.order != library.BookOrderTitle {
		t.Fatalf("order after apply = %d, want title", screen.order)
	}
	first := receiveLibraryScreenEvent(t, source.calls)
	if first.text != "s" || first.scope != library.BookScopeAll || first.order != library.BookOrderTitle || first.ctx == nil {
		t.Fatalf("first sort call = %+v, want all/s/title with context", first)
	}
	if !screen.pending {
		t.Fatal("changed sort order did not wait for its result")
	}
	source.replies <- librarySortReply{books: []library.Entry{bookC, selectedBook, bookA}}
	apply := receiveLibraryScreenEvent(t, callbacks)
	if !screen.pending {
		t.Fatal("queued sorted result changed state before delivery")
	}
	apply()
	if screen.pending || !slices.Equal(librarySortKeys(screen.results.books), []string{"c.fb2", "b.fb2", "a.fb2"}) {
		t.Fatalf("sorted results = %v pending=%t, want c,b,a completed", librarySortKeys(screen.results.books), screen.pending)
	}
	if screen.selection.selected != 1 {
		t.Errorf("selection after present EntryID = %d, want 1", screen.selection.selected)
	}
	if entry, ok := screen.selectedBook(); !ok || entry.ID != selectedBook.ID {
		t.Errorf("selected book after sort = %v (%t), want preserved %v", entry.ID, ok, selectedBook.ID)
	}

	// Reapplying the already-active order does not re-request or change state.
	beforeResults := slices.Clone(screen.results.books)
	beforeSelection := screen.selection
	screen.applySortOrder(library.BookOrderTitle, enqueue)
	assertLibrarySortNoCall(t, source, "reapply active order")
	assertLibrarySortNoCallback(t, callbacks, "reapply active order")
	if screen.order != library.BookOrderTitle || screen.selection != beforeSelection ||
		!reflect.DeepEqual(screen.results.books, beforeResults) || screen.pending {
		t.Fatalf("reapply changed state: order=%d selection=%+v results=%v pending=%t",
			screen.order, screen.selection, librarySortKeys(screen.results.books), screen.pending)
	}

	// Applying another order with a list that omits the selected EntryID falls
	// back to the first row.
	screen.applySortOrder(library.BookOrderAuthor, enqueue)
	second := receiveLibraryScreenEvent(t, source.calls)
	if second.text != "s" || second.scope != library.BookScopeAll || second.order != library.BookOrderAuthor {
		t.Fatalf("second sort call = %+v, want all/s/author", second)
	}
	source.replies <- librarySortReply{books: []library.Entry{bookA, bookC}}
	receiveLibraryScreenEvent(t, callbacks)()
	if screen.selection.selected != 0 || !slices.Equal(librarySortKeys(screen.results.books), []string{"a.fb2", "c.fb2"}) {
		t.Fatalf("missing EntryID left selection=%d results=%v, want first row a,c",
			screen.selection.selected, librarySortKeys(screen.results.books))
	}
	if entry, ok := screen.selectedBook(); !ok || entry.ID != bookA.ID {
		t.Fatalf("fallback selected book = %v (%t), want %v", entry.ID, ok, bookA.ID)
	}

	// An empty sorted result selects zero and yields no selectable book.
	screen.applySortOrder(library.BookOrderSeries, enqueue)
	third := receiveLibraryScreenEvent(t, source.calls)
	if third.order != library.BookOrderSeries || third.scope != library.BookScopeAll || third.text != "s" {
		t.Fatalf("third sort call = %+v, want all/s/series", third)
	}
	source.replies <- librarySortReply{}
	receiveLibraryScreenEvent(t, callbacks)()
	if screen.selection.selected != 0 {
		t.Errorf("empty result selection = %d, want 0", screen.selection.selected)
	}
	if entry, ok := screen.selectedBook(); ok {
		t.Errorf("empty result selected unexpected book %v", entry.ID)
	}

	// A stale queued completion after another order change cannot win.
	screen.applySortOrder(library.BookOrderTitle, enqueue)
	oldCall := receiveLibraryScreenEvent(t, source.calls)
	if oldCall.order != library.BookOrderTitle {
		t.Fatalf("stale candidate call order = %d, want title", oldCall.order)
	}
	source.replies <- librarySortReply{books: []library.Entry{bookC, selectedBook}}
	oldApply := receiveLibraryScreenEvent(t, callbacks)
	screen.applySortOrder(library.BookOrderAuthor, enqueue)
	if !errors.Is(oldCall.ctx.Err(), context.Canceled) {
		t.Fatalf("replacement sort left old context err = %v, want context.Canceled", oldCall.ctx.Err())
	}
	newCall := receiveLibraryScreenEvent(t, source.calls)
	if newCall.order != library.BookOrderAuthor || newCall.text != "s" || newCall.scope != library.BookScopeAll || newCall.ctx == nil {
		t.Fatalf("replacement sort call = %+v, want all/s/author", newCall)
	}
	oldApply()
	if !screen.pending || screen.order != library.BookOrderAuthor || len(screen.results.books) != 0 {
		t.Fatalf("stale completion changed state: pending=%t order=%d books=%v",
			screen.pending, screen.order, librarySortKeys(screen.results.books))
	}
	source.replies <- librarySortReply{books: []library.Entry{bookC, bookA}}
	receiveLibraryScreenEvent(t, callbacks)()
	if screen.pending || !slices.Equal(librarySortKeys(screen.results.books), []string{"c.fb2", "a.fb2"}) {
		t.Fatalf("latest sorted result = %v pending=%t, want c,a", librarySortKeys(screen.results.books), screen.pending)
	}

	// A later normal query edit must not carry EntryID preservation. The old
	// selected book is present at a non-first index, so preserving it would be
	// visible.
	screen.resultsFocused = false
	if !screen.edit(0, 'x') || screen.query != "sx" {
		t.Fatalf("query edit left query %q, want sx", screen.query)
	}
	if screen.selection != (openList{}) || len(screen.results.books) != 0 || screen.pending {
		t.Fatalf("query edit left selection=%+v books=%v pending=%t", screen.selection,
			librarySortKeys(screen.results.books), screen.pending)
	}
	enqueue, callbacks = librarySortCallbacks()
	screen.requestSearch(0, library.EntryID{}, enqueue)
	editCall := receiveLibraryScreenEvent(t, source.calls)
	if editCall.text != "sx" || editCall.scope != library.BookScopeAll || editCall.order != library.BookOrderAuthor || editCall.ctx == nil {
		t.Fatalf("edited query call = %+v, want all/sx/author", editCall)
	}
	source.replies <- librarySortReply{books: []library.Entry{bookA, selectedBook, bookC}}
	receiveLibraryScreenEvent(t, callbacks)()
	if screen.selection.selected != 0 {
		t.Errorf("query edit selected %d, want first row 0 instead of old book c", screen.selection.selected)
	}
	if entry, ok := screen.selectedBook(); !ok || entry.ID != bookA.ID {
		t.Errorf("query edit selected book = %v (%t), want %v", entry.ID, ok, bookA.ID)
	}

	// Switching to Title mode passes BookScopeTitle and the captured order.
	screen.switchMode(-1)
	if screen.mode != librarySearchTitles {
		t.Fatalf("switch from all left mode %v, want titles", screen.mode)
	}
	enqueue, callbacks = librarySortCallbacks()
	screen.scheduleSearch(enqueue)
	titleCall := receiveLibraryScreenEvent(t, source.calls)
	if titleCall.text != "sx" || titleCall.scope != library.BookScopeTitle || titleCall.order != library.BookOrderAuthor || titleCall.ctx == nil {
		t.Fatalf("title mode call = %+v, want title/sx/author", titleCall)
	}
	source.replies <- librarySortReply{books: []library.Entry{selectedBook}}
	receiveLibraryScreenEvent(t, callbacks)()
	if !slices.Equal(librarySortKeys(screen.results.books), []string{"b.fb2"}) {
		t.Fatalf("title mode results = %v, want b.fb2", librarySortKeys(screen.results.books))
	}

	// Name modes call their name search and preserve names order regardless of
	// the active book sort order.
	screen.switchMode(-1)
	if screen.mode != librarySearchSeries {
		t.Fatalf("switch from titles left mode %v, want series", screen.mode)
	}
	source.seriesNames = []string{"S Series Two", "S Series One"}
	enqueue, callbacks = librarySortCallbacks()
	screen.scheduleSearch(enqueue)
	if query := receiveLibraryScreenEvent(t, source.seriesQueries); query != "sx" {
		t.Fatalf("series search query = %q, want sx", query)
	}
	receiveLibraryScreenEvent(t, callbacks)()
	if !slices.Equal(screen.results.names, source.seriesNames) || screen.order != library.BookOrderAuthor {
		t.Fatalf("series names = %v order=%d, want source order unchanged and order author",
			screen.results.names, screen.order)
	}
	assertLibrarySortNoCall(t, source, "series search")

	screen.switchMode(-1)
	if screen.mode != librarySearchAuthors {
		t.Fatalf("switch from series left mode %v, want authors", screen.mode)
	}
	source.authorNames = []string{"S Author Two", "S Author One"}
	enqueue, callbacks = librarySortCallbacks()
	screen.scheduleSearch(enqueue)
	if query := receiveLibraryScreenEvent(t, source.authorQueries); query != "sx" {
		t.Fatalf("author search query = %q, want sx", query)
	}
	receiveLibraryScreenEvent(t, callbacks)()
	if !slices.Equal(screen.results.names, source.authorNames) || screen.order != library.BookOrderAuthor {
		t.Fatalf("author names = %v order=%d, want source order unchanged and order author",
			screen.results.names, screen.order)
	}
	assertLibrarySortNoCall(t, source, "author search")
}

func TestTC05_LibrarySortGroupsCancelAndReopen(t *testing.T) {
	t.Run("author group sorting and canceled return", func(t *testing.T) {
		source := newLibrarySortTestSource()
		enqueue, callbacks := librarySortCallbacks()
		nameList := []string{"First s", "Second s", "Third s"}
		parentSelection := openList{selected: 1, top: 1}
		bookA := librarySortEntry("g-a.fb2", "Group A", "Second s")
		selectedBook := librarySortEntry("g-b.fb2", "Group B", "Second s")
		bookC := librarySortEntry("g-c.fb2", "Group C", "Second s")
		screen := &libraryScreen{
			source:    source.stub(),
			mode:      librarySearchAuthors,
			query:     "s query",
			order:     libraryDefaultOrder,
			results:   librarySearchResult{names: nameList},
			selection: parentSelection,
		}
		defer screen.cancelSearch()

		screen.openGroup(enqueue)
		openCall := receiveLibraryScreenEvent(t, source.calls)
		if openCall.text != "Second s" || openCall.scope != library.BookScopeAuthor ||
			openCall.order != library.BookOrderAuthor || openCall.ctx == nil {
			t.Fatalf("open group call = %+v, want author/Second s/author-default", openCall)
		}
		source.replies <- librarySortReply{books: []library.Entry{bookA, selectedBook, bookC}}
		receiveLibraryScreenEvent(t, callbacks)()
		if screen.group == nil || screen.group.name != "Second s" || screen.pending ||
			!slices.Equal(librarySortKeys(screen.results.books), []string{"g-a.fb2", "g-b.fb2", "g-c.fb2"}) {
			t.Fatalf("opened group = %+v pending=%t books=%v", screen.group, screen.pending,
				librarySortKeys(screen.results.books))
		}
		if screen.resultsFocused || screen.query != "" || screen.mode != librarySearchAll ||
			screen.group.scope != library.BookScopeAuthor {
			t.Fatalf("open group state focused=%t query=%q mode=%v group=%+v, want field focus with empty query",
				screen.resultsFocused, screen.query, screen.mode, screen.group)
		}
		screen.move(1)
		if screen.selection.selected != 1 {
			t.Fatalf("group selection = %d, want 1", screen.selection.selected)
		}

		// Sorting a group re-requests the exact group name, not the query, and
		// preserves a selected entry that remains in the group.
		screen.applySortOrder(library.BookOrderSeries, enqueue)
		sortCall := receiveLibraryScreenEvent(t, source.calls)
		if sortCall.text != "Second s" || sortCall.scope != library.BookScopeAuthor || sortCall.order != library.BookOrderSeries {
			t.Fatalf("group sort call = %+v, want author/Second s/series", sortCall)
		}
		source.replies <- librarySortReply{books: []library.Entry{bookC, bookA, selectedBook}}
		receiveLibraryScreenEvent(t, callbacks)()
		if screen.group == nil || screen.group.name != "Second s" ||
			!slices.Equal(librarySortKeys(screen.results.books), []string{"g-c.fb2", "g-a.fb2", "g-b.fb2"}) ||
			screen.selection.selected != 2 {
			t.Fatalf("sorted group = %+v selection=%d books=%v", screen.group, screen.selection.selected,
				librarySortKeys(screen.results.books))
		}
		if entry, ok := screen.selectedBook(); !ok || entry.ID != selectedBook.ID {
			t.Fatalf("group selected book = %v (%t), want %v", entry.ID, ok, selectedBook.ID)
		}

		// A queued sorted completion cannot overwrite the restored name list
		// after closing the group, and the group's local sort order does not
		// overwrite the saved parent order.
		screen.applySortOrder(library.BookOrderTitle, enqueue)
		staleCall := receiveLibraryScreenEvent(t, source.calls)
		source.replies <- librarySortReply{books: []library.Entry{selectedBook}}
		staleApply := receiveLibraryScreenEvent(t, callbacks)
		if !screen.closeGroup() {
			t.Fatal("closeGroup returned false with open group")
		}
		if !errors.Is(staleCall.ctx.Err(), context.Canceled) {
			t.Fatalf("closing group left sorted request err = %v, want context.Canceled", staleCall.ctx.Err())
		}
		if screen.group != nil || screen.selection != parentSelection || screen.pending ||
			!slices.Equal(screen.results.names, nameList) || len(screen.results.books) != 0 ||
			screen.order != library.BookOrderAuthor || screen.query != "s query" {
			t.Fatalf("closeGroup state group=%+v selection=%+v pending=%t names=%v books=%v order=%d query=%q",
				screen.group, screen.selection, screen.pending, screen.results.names,
				librarySortKeys(screen.results.books), screen.order, screen.query)
		}
		if screen.resultsFocused {
			t.Error("closed group kept book-list logical focus")
		}
		staleApply()
		if screen.group != nil || screen.selection != parentSelection ||
			!slices.Equal(screen.results.names, nameList) || len(screen.results.books) != 0 ||
			screen.order != library.BookOrderAuthor {
			t.Fatalf("stale group completion changed restored names: group=%+v selection=%+v names=%v books=%v order=%d",
				screen.group, screen.selection, screen.results.names, librarySortKeys(screen.results.books), screen.order)
		}

		// Reopening a group inherits the restored parent order, not the group's
		// discarded local sort.
		enqueue, callbacks = librarySortCallbacks()
		screen.openGroup(enqueue)
		reopenCall := receiveLibraryScreenEvent(t, source.calls)
		if reopenCall.text != "Second s" || reopenCall.scope != library.BookScopeAuthor ||
			reopenCall.order != library.BookOrderAuthor || reopenCall.ctx == nil {
			t.Fatalf("reopened group call = %+v, want author/Second s/author", reopenCall)
		}
		source.replies <- librarySortReply{books: []library.Entry{selectedBook}}
		receiveLibraryScreenEvent(t, callbacks)()
		if screen.group == nil || screen.group.name != "Second s" ||
			!slices.Equal(librarySortKeys(screen.results.books), []string{"g-b.fb2"}) {
			t.Fatalf("reopened group = %+v books=%v", screen.group, librarySortKeys(screen.results.books))
		}
	})

	t.Run("series group scope and close/reopen default", func(t *testing.T) {
		source := newLibrarySortTestSource()
		enqueue, callbacks := librarySortCallbacks()
		screen := &libraryScreen{
			source:    source.stub(),
			mode:      librarySearchSeries,
			query:     "s series",
			order:     library.BookOrderTitle,
			results:   librarySearchResult{names: []string{"Target s"}},
			selection: openList{selected: 0},
		}
		defer screen.cancelSearch()

		screen.openGroup(enqueue)
		openCall := receiveLibraryScreenEvent(t, source.calls)
		if openCall.text != "Target s" || openCall.scope != library.BookScopeSeries || openCall.order != library.BookOrderTitle {
			t.Fatalf("series group open call = %+v, want series/Target s/title", openCall)
		}
		source.replies <- librarySortReply{books: []library.Entry{librarySortEntry("s-1.fb2", "S One", "Author")}}
		receiveLibraryScreenEvent(t, callbacks)()
		screen.applySortOrder(library.BookOrderSeries, enqueue)
		sortCall := receiveLibraryScreenEvent(t, source.calls)
		if sortCall.text != "Target s" || sortCall.scope != library.BookScopeSeries || sortCall.order != library.BookOrderSeries {
			t.Fatalf("series group sort call = %+v, want series/Target s/series", sortCall)
		}
		source.replies <- librarySortReply{books: []library.Entry{librarySortEntry("s-1.fb2", "S One", "Author")}}
		receiveLibraryScreenEvent(t, callbacks)()

		// Closing the library screen cancels pending group work and a reopened
		// screen starts with the default order.
		enqueue, _ = librarySortCallbacks()
		screen.applySortOrder(library.BookOrderAuthor, enqueue)
		pendingCall := receiveLibraryScreenEvent(t, source.calls)
		r := reader{
			libraryScreen: screen,
			opener: bookDialog{
				active: true,
				tab:    librariesTab,
				libraries: []library.RegistryEntry{{
					Name: "Lib",
					Path: t.TempDir(),
				}},
				librariesList: openList{selected: 0},
			},
		}
		if err := r.closeLibraryScreen(nil); err != nil {
			t.Fatalf("closeLibraryScreen: %v", err)
		}
		if r.libraryScreen != nil || screen.pending || !errors.Is(pendingCall.ctx.Err(), context.Canceled) {
			t.Fatalf("close screen left reader=%+v pending=%t ctxErr=%v", r.libraryScreen, screen.pending, pendingCall.ctx.Err())
		}
		if err := r.openLibraryScreen(nil); err != nil {
			t.Fatalf("reopen library screen: %v", err)
		}
		reopened := r.libraryScreen
		if reopened == nil || reopened == screen {
			t.Fatalf("reopened screen = %+v, want fresh screen", reopened)
		}
		defer reopened.cancelSearch()
		defer reopened.cancelIndex()
		if reopened.order != library.BookOrderAuthor || reopened.resultsFocused || reopened.sortMenu != nil ||
			reopened.query != "" || reopened.mode != librarySearchAll ||
			len(reopened.results.books) != 0 || len(reopened.results.names) != 0 {
			t.Fatalf("reopened screen = %+v, want empty author-order state", reopened)
		}
		if reopened.entry.Name != "Lib" {
			t.Errorf("reopened entry = %+v, want Lib", reopened.entry)
		}
	})
}

func TestTC06_LibrarySortDefaultsAuthorAndKeepsActiveOrder(t *testing.T) {
	if libraryDefaultOrder != library.BookOrderAuthor {
		t.Fatalf("libraryDefaultOrder = %d, want BookOrderAuthor", libraryDefaultOrder)
	}
	root := t.TempDir()
	writeLibrarySortFixture(t, root)
	entry := library.RegistryEntry{Name: "Fixture", Path: root}
	r := reader{opener: bookDialog{
		active:        true,
		tab:           librariesTab,
		libraries:     []library.RegistryEntry{entry},
		librariesList: openList{},
	}}
	if err := r.openLibraryScreen(nil); err != nil {
		t.Fatalf("openLibraryScreen: %v", err)
	}
	screen := r.libraryScreen
	if screen == nil {
		t.Fatal("openLibraryScreen did not create a screen")
	}
	defer screen.cancelSearch()
	if screen.order != library.BookOrderAuthor {
		t.Fatalf("fresh screen order = %d, want BookOrderAuthor", screen.order)
	}
	dir, ok := screen.source.(*library.Directory)
	if !ok {
		t.Fatalf("fresh screen source = %T, want *library.Directory", screen.source)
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

	recorder := &librarySortRecordingSource{libraryScreenSource: screen.source}
	screen.source = recorder
	enqueue, callbacks := librarySortCallbacks()
	for _, ch := range librarySortFixtureQuery {
		if !screen.edit(0, ch) {
			t.Fatalf("editor rejected %q", ch)
		}
	}
	screen.scheduleSearch(enqueue)
	apply := receiveLibraryScreenEvent(t, callbacks)
	if !screen.pending || len(screen.results.books) != 0 || screen.sortMenu != nil {
		t.Fatalf("first query before callback: pending=%t books=%v menu=%+v",
			screen.pending, librarySortKeys(screen.results.books), screen.sortMenu)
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
	if !slices.Equal(librarySortKeys(screen.results.books), authorKeys) {
		t.Fatalf("first query author keys = %v, want %v", librarySortKeys(screen.results.books), authorKeys)
	}
	if screen.sortMenu != nil || screen.resultsFocused || screen.pending {
		t.Fatalf("first query changed focus/menu: focused=%t menu=%+v pending=%t",
			screen.resultsFocused, screen.sortMenu, screen.pending)
	}
	selected, ok := screen.selectedBook()
	if !ok || selected.ID.Key != librarySortLateKey() {
		t.Fatalf("first selected book = %v (%t), want late author-first %q", selected.ID, ok, librarySortLateKey())
	}
	if got, want := libraryResultLabel(selected), "Aaa Late. Mmm Series. Книга sorting"; got != want {
		t.Errorf("foreign-language label = %q, want unchanged %q", got, want)
	}

	// Opening the menu initializes from the active order and clamps at both ends.
	screen.resultsFocused = true
	r.libraryScreen = screen
	if err := r.librarySortShortcut(nil); err != nil {
		t.Fatalf("open sort menu: %v", err)
	}
	if screen.sortMenu == nil || screen.sortMenu.selected != library.BookOrderAuthor {
		t.Fatalf("opened menu = %+v, want Author selected", screen.sortMenu)
	}
	screen.moveSort(-4)
	if screen.sortMenu == nil || screen.sortMenu.selected != library.BookOrderAuthor {
		t.Fatalf("Up clamp left menu = %+v, want Author", screen.sortMenu)
	}
	screen.moveSort(1)
	if screen.sortMenu == nil || screen.sortMenu.selected != library.BookOrderSeries {
		t.Fatalf("Down from Author left menu = %+v, want Series", screen.sortMenu)
	}
	screen.moveSort(4)
	if screen.sortMenu == nil || screen.sortMenu.selected != library.BookOrderTitle {
		t.Fatalf("Down clamp left menu = %+v, want Title", screen.sortMenu)
	}
	screen.moveSort(1)
	if screen.sortMenu == nil || screen.sortMenu.selected != library.BookOrderTitle {
		t.Fatalf("Down past Title left menu = %+v, want Title", screen.sortMenu)
	}
	beforeCancel := len(recorder.list())
	if err := r.closeLibrarySort(nil, false); err != nil {
		t.Fatalf("cancel sort menu: %v", err)
	}
	if screen.sortMenu != nil || len(recorder.list()) != beforeCancel ||
		!slices.Equal(librarySortKeys(screen.results.books), authorKeys) {
		t.Fatalf("cancel changed state: menu=%+v calls=%d books=%v",
			screen.sortMenu, len(recorder.list()), librarySortKeys(screen.results.books))
	}

	// Switching order changes the top-level result list and preserves selection.
	screen.resultsFocused = true
	enqueue, callbacks = librarySortCallbacks()
	screen.applySortOrder(library.BookOrderSeries, enqueue)
	apply = receiveLibraryScreenEvent(t, callbacks)
	if !screen.pending || screen.order != library.BookOrderSeries {
		t.Fatalf("series switch pending=%t order=%d, want pending Series", screen.pending, screen.order)
	}
	apply()
	calls = recorder.list()
	last := calls[len(calls)-1]
	if last.text != librarySortFixtureQuery || last.scope != library.BookScopeAll ||
		last.order != library.BookOrderSeries || last.ctx == nil {
		t.Fatalf("series query call = %+v, want all/sort/series", last)
	}
	seriesKeys := librarySortSeriesKeys()
	if !slices.Equal(librarySortKeys(screen.results.books), seriesKeys) {
		t.Fatalf("series keys = %v, want %v", librarySortKeys(screen.results.books), seriesKeys)
	}
	if entry, ok := screen.selectedBook(); !ok || entry.ID.Key != librarySortLateKey() {
		t.Fatalf("series switch selection = %v (%t), want preserved %q", entry.ID, ok, librarySortLateKey())
	}

	// Author search and group requests carry the active order.
	screen.switchMode(1)
	if screen.mode != librarySearchAuthors {
		t.Fatalf("switch mode = %v, want authors", screen.mode)
	}
	enqueue, callbacks = librarySortCallbacks()
	screen.scheduleSearch(enqueue)
	namesApply := receiveLibraryScreenEvent(t, callbacks)
	namesApply()
	if screen.pending || screen.mode != librarySearchAuthors {
		t.Fatalf("author search state pending=%t mode=%v", screen.pending, screen.mode)
	}
	authorIndex := slices.Index(screen.results.names, "Sort Author 000")
	if authorIndex < 0 {
		t.Fatalf("author results = %v, want Sort Author 000", screen.results.names)
	}
	screen.selection = openList{selected: authorIndex}
	enqueue, callbacks = librarySortCallbacks()
	screen.openGroup(enqueue)
	groupApply := receiveLibraryScreenEvent(t, callbacks)
	if !screen.pending || screen.group == nil || screen.group.name != "Sort Author 000" {
		t.Fatalf("group start pending=%t group=%+v", screen.pending, screen.group)
	}
	groupApply()
	calls = recorder.list()
	last = calls[len(calls)-1]
	if last.text != "Sort Author 000" || last.scope != library.BookScopeAuthor ||
		last.order != library.BookOrderSeries || last.ctx == nil {
		t.Fatalf("group lookup call = %+v, want author/Sort Author 000/series", last)
	}
	groupSeriesKeys := []string{librarySortExactKey(1), librarySortExactKey(0)}
	if !slices.Equal(librarySortKeys(screen.results.books), groupSeriesKeys) {
		t.Fatalf("group series keys = %v, want %v", librarySortKeys(screen.results.books), groupSeriesKeys)
	}
	if entry, ok := screen.selectedBook(); !ok || entry.ID.Key != librarySortExactKey(1) {
		t.Fatalf("group first selection = %v (%t), want %q", entry.ID, ok, librarySortExactKey(1))
	}

	enqueue, callbacks = librarySortCallbacks()
	screen.applySortOrder(library.BookOrderTitle, enqueue)
	groupTitleApply := receiveLibraryScreenEvent(t, callbacks)
	groupTitleApply()
	calls = recorder.list()
	last = calls[len(calls)-1]
	if last.text != "Sort Author 000" || last.scope != library.BookScopeAuthor ||
		last.order != library.BookOrderTitle || last.ctx == nil {
		t.Fatalf("group title lookup call = %+v, want author/Sort Author 000/title", last)
	}
	groupTitleKeys := []string{librarySortExactKey(0), librarySortExactKey(1)}
	if !slices.Equal(librarySortKeys(screen.results.books), groupTitleKeys) {
		t.Fatalf("group title keys = %v, want %v", librarySortKeys(screen.results.books), groupTitleKeys)
	}
	if entry, ok := screen.selectedBook(); !ok || entry.ID.Key != librarySortExactKey(1) {
		t.Fatalf("group title selection = %v (%t), want preserved %q", entry.ID, ok, librarySortExactKey(1))
	}
	if screen.selection.selected != 1 {
		t.Errorf("group title selection index = %d, want 1", screen.selection.selected)
	}

	// Closing and reopening the library screen returns to Author order.
	if err := r.closeLibraryScreen(nil); err != nil {
		t.Fatalf("closeLibraryScreen: %v", err)
	}
	if r.libraryScreen != nil {
		t.Fatalf("closed library screen = %+v, want nil", r.libraryScreen)
	}
	if err := r.openLibraryScreen(nil); err != nil {
		t.Fatalf("reopen library screen: %v", err)
	}
	reopened := r.libraryScreen
	if reopened == nil || reopened == screen {
		t.Fatalf("reopened screen = %+v, want fresh screen", reopened)
	}
	defer reopened.cancelSearch()
	if reopened.order != library.BookOrderAuthor || reopened.query != "" ||
		reopened.mode != librarySearchAll || reopened.resultsFocused || reopened.sortMenu != nil ||
		len(reopened.results.books) != 0 || len(reopened.results.names) != 0 {
		t.Fatalf("reopened screen = %+v, want fresh author-order empty state", reopened)
	}
}

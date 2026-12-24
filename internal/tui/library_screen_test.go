package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"ader/internal/book"
	"ader/internal/history"
	"ader/internal/library"

	"github.com/jroimartin/gocui"
)

type libraryScreenSourceStub struct {
	findBooks      func(context.Context, string, library.BookScope, library.BookOrder) ([]library.Entry, int, error)
	findGroupBooks func(context.Context, string, string, library.BookScope, library.BookOrder) ([]library.Entry, int, error)
	author         func(context.Context, string) ([]string, error)
	series         func(context.Context, string) ([]string, error)
	open           func(context.Context, library.EntryID) (*book.Book, book.Location, error)
	status         func() library.IndexStatus
}

func (s libraryScreenSourceStub) FindBooks(ctx context.Context, text string, scope library.BookScope, order library.BookOrder) ([]library.Entry, int, error) {
	return s.findBooks(ctx, text, scope, order)
}

func (s libraryScreenSourceStub) FindGroupBooks(ctx context.Context, query, name string, scope library.BookScope, order library.BookOrder) ([]library.Entry, int, error) {
	if s.findGroupBooks == nil {
		return nil, 0, nil
	}
	return s.findGroupBooks(ctx, query, name, scope, order)
}

func (s libraryScreenSourceStub) SearchAuthors(ctx context.Context, query string) ([]string, error) {
	return s.author(ctx, query)
}

func (s libraryScreenSourceStub) SearchSeries(ctx context.Context, query string) ([]string, error) {
	return s.series(ctx, query)
}

func (s libraryScreenSourceStub) OpenWithLocation(ctx context.Context, id library.EntryID) (*book.Book, book.Location, error) {
	return s.open(ctx, id)
}

func (s libraryScreenSourceStub) Status() library.IndexStatus {
	if s.status == nil {
		return library.IndexStatus{}
	}
	return s.status()
}

func receiveLibraryScreenEvent[T any](t *testing.T, events <-chan T) T {
	t.Helper()
	select {
	case event := <-events:
		return event
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for library search")
		var zero T
		return zero
	}
}

func TestTC05_LibraryScreenDiscardsStaleSearches(t *testing.T) {
	type request struct {
		ctx   context.Context
		query string
	}
	started := make(chan request, 1)
	allCallbacks := make(chan func(), 1)
	authorCalls := make(chan string, 2)
	authorCallbacks := make(chan func(), 2)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	searchErr := errors.New("old search error")
	oldBook := library.Entry{ID: library.EntryID{Key: "old.fb2"}}
	screen := LibrarySearchPresenter{
		Order: LibraryDefaultOrder,
		Query: "С",
		Results: LibrarySearchResult{
			Books: []library.Entry{oldBook},
			Total: 2,
			Err:   searchErr,
		},
		Selection: OpenList{Selected: 3, Top: 2},
		Source: libraryScreenSourceStub{
			findBooks: func(ctx context.Context, text string, scope library.BookScope, order library.BookOrder) ([]library.Entry, int, error) {
				if scope != library.BookScopeAll || order != library.BookOrderAuthor {
					t.Errorf("book search scope=%d order=%d, want all and author default", scope, order)
				}
				started <- request{ctx: ctx, query: text}
				select {
				case <-ctx.Done():
				case <-release:
				}
				// Return a result even when canceled so the screen must discard it.
				return []library.Entry{oldBook}, 2, nil
			},
			author: func(_ context.Context, query string) ([]string, error) {
				authorCalls <- query
				return []string{query}, nil
			},
		},
	}
	defer screen.CancelSearch()

	// Seed a pending timer far in the future so replacing it requires no wall-clock race.
	pendingTimer := time.AfterFunc(time.Hour, func() {})
	defer pendingTimer.Stop()
	screen.Timer = pendingTimer
	for _, ch := range "е́" {
		if !screen.Edit(0, ch) {
			t.Fatalf("editor rejected %q", ch)
		}
	}
	screen.ScheduleSearch(func(apply func()) { allCallbacks <- apply })
	if pendingTimer.Stop() {
		t.Error("rapid edits left the prior debounce timer armed")
	}
	if !screen.Pending || screen.Selection != (OpenList{}) ||
		!reflect.DeepEqual(screen.Results, LibrarySearchResult{}) {
		t.Fatalf("query edit left pending=%t, selection=%+v, results=%+v", screen.Pending, screen.Selection, screen.Results)
	}
	first := receiveLibraryScreenEvent(t, started)
	if first.query != "Се́" {
		t.Fatalf("dispatched query = %q, want latest text %q", first.query, "Се́")
	}

	screen.SwitchMode(1)
	if !errors.Is(first.ctx.Err(), context.Canceled) {
		t.Fatal("changing mode did not cancel the running search")
	}
	scheduleAuthor := func() {
		screen.ScheduleSearch(func(apply func()) { authorCallbacks <- apply })
	}
	scheduleAuthor()
	if got := receiveLibraryScreenEvent(t, authorCalls); got != first.query {
		t.Errorf("changed mode dispatched %q, want preserved query %q", got, first.query)
	}
	stale := receiveLibraryScreenEvent(t, authorCallbacks)
	if !screen.Pending || len(screen.Results.Names) != 0 {
		t.Fatal("worker applied author results before the queue callback")
	}
	select {
	case <-allCallbacks:
		t.Fatal("canceled book search enqueued its results")
	default:
	}

	if !screen.Edit(gocui.KeyBackspace2, 0) || screen.Query != "Се" {
		t.Fatalf("backspace left query %q, want Се", screen.Query)
	}
	scheduleAuthor()
	stale()
	if !screen.Pending || len(screen.Results.Names) != 0 {
		t.Fatal("outdated queue callback changed current search state")
	}
	if got := receiveLibraryScreenEvent(t, authorCalls); got != "Се" {
		t.Errorf("replacement search dispatched %q, want Се", got)
	}
	receiveLibraryScreenEvent(t, authorCallbacks)()
	if screen.Pending || !slices.Equal(screen.Results.Names, []string{"Се"}) {
		t.Fatalf("applying latest callback left pending=%t, results=%+v", screen.Pending, screen.Results)
	}

	scheduleAuthor()
	receiveLibraryScreenEvent(t, authorCalls)
	canceled := receiveLibraryScreenEvent(t, authorCallbacks)
	screen.CancelSearch()
	canceled()
	if screen.Pending || !reflect.DeepEqual(screen.Results, LibrarySearchResult{}) {
		t.Fatal("explicitly canceled callback changed search state")
	}

	for range "Се" {
		screen.Edit(gocui.KeyBackspace, 0)
	}
	screen.Edit(gocui.KeySpace, 0)
	scheduleAuthor()
	if screen.Query != " " || screen.Pending || screen.Timer != nil || screen.Cancel != nil ||
		!reflect.DeepEqual(screen.Results, LibrarySearchResult{}) {
		t.Fatalf("blank input left query=%q, pending=%t, timer=%v, results=%+v",
			screen.Query, screen.Pending, screen.Timer, screen.Results)
	}
	select {
	case query := <-authorCalls:
		t.Fatalf("blank input dispatched a search for %q", query)
	default:
	}
}

func TestTC06_LibraryScreenSelectionAndLabels(t *testing.T) {
	entries := []library.Entry{
		{ID: library.EntryID{Key: "folder/untitled.fb2"}},
		{ID: library.EntryID{Key: "folder/book.fb2"}, Metadata: book.Metadata{
			Title: "Книга\nдва", Authors: []string{"A\tB", "C"},
		}},
	}
	screen := LibrarySearchPresenter{Order: LibraryDefaultOrder, Results: LibrarySearchResult{Books: entries}}
	for _, tc := range []struct {
		step  int
		index int
	}{{-5, 0}, {1, 1}, {5, 1}, {-1, 0}} {
		screen.Move(tc.step)
		if entry, ok := screen.SelectedBook(); !ok || entry.ID != entries[tc.index].ID {
			t.Errorf("moving by %d selected %v (%t), want %v", tc.step, entry.ID, ok, entries[tc.index].ID)
		}
	}
	for i, want := range []string{"untitled.fb2", "A B, C. Книга два"} {
		if got := LibraryResultLabel(entries[i]); got != want {
			t.Errorf("label for %q = %q, want %q", entries[i].ID.Key, got, want)
		}
	}

	screen.SwitchMode(-1)
	screen.Results.Books = entries
	if entry, ok := screen.SelectedBook(); !ok || entry.ID != entries[0].ID {
		t.Errorf("title search selected %v (%t), want %v", entry.ID, ok, entries[0].ID)
	}
	for _, tc := range []struct {
		name      string
		mode      LibrarySearchMode
		result    LibrarySearchResult
		pending   bool
		selection int
	}{
		{name: "authors", mode: LibrarySearchAuthors, result: LibrarySearchResult{Books: entries, Names: []string{"Author"}}},
		{name: "series", mode: LibrarySearchSeries, result: LibrarySearchResult{Books: entries, Names: []string{"Series"}}},
		{name: "error", result: LibrarySearchResult{Books: entries, Err: errors.New("search failed")}},
		{name: "pending", result: LibrarySearchResult{Books: entries}, pending: true},
		{name: "empty"},
		{name: "missing", result: LibrarySearchResult{Books: entries}, selection: len(entries)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			screen.SwitchMode(int(tc.mode - screen.Mode))
			screen.Results, screen.Pending, screen.Selection.Selected = tc.result, tc.pending, tc.selection
			if entry, ok := screen.SelectedBook(); ok {
				t.Errorf("selected unexpected book %v", entry.ID)
			}
		})
	}
}

func TestTC07_LibraryScreenReturnsToRegistryAndOpensBook(t *testing.T) {
	root, state := t.TempDir(), t.TempDir()
	for _, key := range []string{"XDG_STATE_HOME", "LOCALAPPDATA", "HOME", "USERPROFILE"} {
		t.Setenv(key, state)
	}
	nested := filepath.Join(root, "nested")
	if err := os.Mkdir(nested, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(nested, "book.fb2")
	unavailable := filepath.Join(nested, "a-book.fb2")
	const content = `<FictionBook><description><title-info><book-title>Ветер</book-title>
		</title-info></description><body><section><p>Book content</p></section></body></FictionBook>`
	for _, fixture := range []string{unavailable, path} {
		if err := os.WriteFile(fixture, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}

	selected := library.RegistryEntry{Name: "Домашняя 漢界", Path: root}
	libraries := []library.RegistryEntry{{Name: "Other", Path: t.TempDir()}, selected}
	position := OpenList{Selected: 1, Top: 1}
	previousPath := filepath.Join(root, "current.txt")
	r := AppPresenter{Reader: Reader{Loaded: true},
		bookPath: previousPath,

		opener: bookDialog{BookLibrariesPresenter: LibrariesPresenter{Libraries: libraries, LibrariesList: position}, Active: true, Destination: LibraryDialog},
	}
	if err := terminalForTest(&r).selectBook(nil); err != nil {
		t.Fatal(err)
	}
	first := r.libraryScreen
	if first == nil || first.Entry != selected || first.Mode != LibrarySearchAll ||
		first.Order != library.BookOrderAuthor ||
		first.Query != "" || first.Pending || !reflect.DeepEqual(first.Results, LibrarySearchResult{}) {
		t.Fatalf("new screen = %+v, want the selected library with empty all-mode author-order search", first)
	}
	if dir, ok := first.Source.(*library.Directory); !ok || dir.Status() != (library.IndexStatus{}) {
		t.Fatalf("opening screen initialized its snapshot or used unexpected source %T", first.Source)
	}

	shortcut := terminalForTest(&r).readerKey('o', func(*gocui.Gui, *gocui.View) error {
		t.Fatal("reader shortcut ran with library screen active")
		return nil
	})
	for _, handler := range []func(*gocui.Gui, *gocui.View) error{shortcut, terminalForTest(&r).toggleHelp, terminalForTest(&r).toggleNarrationPause} {
		if err := handler(nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	first.Edit(0, '界')
	first.SwitchMode(1)
	if first.Query != "o? 界" || first.Mode != LibrarySearchAuthors || r.HelpOpen {
		t.Fatalf("editing and switching left query %q, mode %v, help open %t", first.Query, first.Mode, r.HelpOpen)
	}

	g := &gocui.Gui{}
	for _, name := range []string{"status", OpenView} {
		if _, err := g.SetView(name, 0, 0, 8, 3); err != gocui.ErrUnknownView {
			t.Fatal(err)
		}
	}
	x, y, width, height, ok := LibraryScreenRect(80, 24)
	if !ok || x != 10 || y != 3 || width != 60 || height != 18 {
		t.Fatalf("modal rectangle = (%d, %d, %d, %d, %t), want (10, 3, 60, 18, true)", x, y, width, height, ok)
	}
	theme := r.activeTheme()
	if err := terminalForTest(&r).drawLibrarySearchPane(g, theme, first, x, y, width); err != nil {
		t.Fatal(err)
	}
	if err := DrawLibraryResultsPane(g, theme, first, x, y+3, width, height-3); err != nil {
		t.Fatal(err)
	}
	searchFrame, err := g.View(LibrarySearchPane + "-frame")
	if err != nil {
		t.Fatal(err)
	}
	if top := libraryFormRow(searchFrame, 0); !strings.HasPrefix(top, "╭[All] [Authors] [Series] [Title]") ||
		!strings.HasSuffix(top, "[Домашняя 漢 界 ]╮") || len([]rune(top)) != width {
		t.Errorf("search frame border = %q, want four English tabs and right-aligned full-width registry label in %d buffer cells", top, width)
	}
	resultsFrame, err := g.View(LibraryResultsView + "-frame")
	if err != nil {
		t.Fatal(err)
	}
	if top := libraryFormRow(resultsFrame, 0); !strings.HasPrefix(top, "╭[Authors]") {
		t.Errorf("results frame border = %q, want author section title", top)
	}
	input, err := g.SetCurrentView(LibrarySearchPane)
	if err != nil {
		t.Fatal(err)
	}
	g.Cursor = true
	if row := strings.TrimRight(libraryFormRow(input, 0), " "); row != " Search: o? 界" {
		t.Errorf("search input row = %q, want query field", row)
	}
	if cx, cy := input.Cursor(); cx != 14 || cy != 0 {
		t.Errorf("search cursor = (%d, %d), want (14, 0)", cx, cy)
	}
	if err := terminalForTest(&r).closeLibraryScreen(g); err != nil {
		t.Fatal(err)
	}
	if r.libraryScreen != nil || g.Cursor || g.CurrentView() == nil || g.CurrentView().Name() != OpenView ||
		!r.opener.Active || r.opener.Destination != LibraryDialog || r.opener.LibrariesList != position {
		t.Fatalf("closing search left screen=%+v, cursor=%t, focus=%v and dialog=%+v",
			r.libraryScreen, g.Cursor, g.CurrentView(), r.opener)
	}
	for _, name := range []string{LibrarySearchPane, LibrarySearchPane + "-frame", LibraryResultsView, LibraryResultsView + "-frame"} {
		if _, err := g.View(name); err != gocui.ErrUnknownView {
			t.Errorf("closing search left %q: %v", name, err)
		}
	}

	if err := terminalForTest(&r).selectBook(nil); err != nil {
		t.Fatal(err)
	}
	reopened := r.libraryScreen
	if reopened == nil || reopened == first || reopened.Entry != selected || reopened.Mode != LibrarySearchAll ||
		reopened.Order != library.BookOrderAuthor || reopened.Query != "" {
		t.Fatalf("reopened search = %+v, want fresh author-order state for %v", reopened, selected)
	}
	defer reopened.CancelSearch()
	for _, ch := range "Ветер" {
		reopened.Edit(0, ch)
	}
	callbacks := make(chan func(), 1)
	reopened.ScheduleSearch(func(apply func()) { callbacks <- apply })
	receiveLibraryScreenEvent(t, callbacks)()
	if entry, ok := reopened.SelectedBook(); !ok || entry.ID.Key != "nested/a-book.fb2" {
		t.Fatalf("selected book = %v (%t), want first fixture", entry.ID, ok)
	}
	if err := os.Remove(unavailable); err != nil {
		t.Fatal(err)
	}
	activateLibraryBookFromMenu(t, &r, g)
	if r.libraryScreen != reopened || reopened.Selection != (OpenList{}) ||
		len(reopened.Results.Books) != 2 || !r.Loaded || r.bookPath != previousPath {
		t.Fatalf("failed open left screen=%+v, reader loaded=%t and path=%q", r.libraryScreen, r.Loaded, r.bookPath)
	}
	if err := DrawLibraryResultsPane(g, theme, reopened, x, y+3, width, height-3); err != nil {
		t.Fatal(err)
	}
	results, err := g.View(LibraryResultsView)
	if err != nil {
		t.Fatal(err)
	}
	if first, second, message := libraryFormRow(results, 0), libraryFormRow(results, 1), libraryFormRow(results, 2); !strings.Contains(first, "Ветер") || !strings.Contains(second, "Ветер") || strings.TrimSpace(message) == "" {
		t.Errorf("failed open displayed rows %q, %q, %q, want both books followed by the error", first, second, message)
	}
	if err := terminalForTest(&r).escapeLibraryScreen(g); err != nil {
		t.Fatal(err)
	}
	if reopened.BookMenu != nil || r.libraryScreen != reopened {
		t.Fatalf("first Escape should close the failed book menu and restore the library: %+v", r.libraryScreen)
	}
	reopened.Move(1)
	if entry, ok := reopened.SelectedBook(); !ok || entry.ID.Key != "nested/book.fb2" {
		t.Fatalf("selected book = %v (%t), want nested fixture", entry.ID, ok)
	}
	activateLibraryBookFromMenu(t, &r, g)
	if r.session != nil {
		defer r.session.Close()
	}
	if r.libraryScreen != nil || r.opener.Active || !r.Loaded || r.bookPath != path ||
		len(r.SourceLines) == 0 || !slices.Equal(r.opener.Libraries, libraries) ||
		g.CurrentView() == nil || g.CurrentView().Name() != "status" {
		t.Fatalf("opening result left path=%q, loaded=%t, lines=%d, screen=%+v, dialog=%+v, focus=%v",
			r.bookPath, r.Loaded, len(r.SourceLines), r.libraryScreen, r.opener, g.CurrentView())
	}
	recents, err := history.Recents()
	if err != nil || len(recents) != 1 || recents[0].Path != path || recents[0].Title != "Ветер" {
		t.Fatalf("reading history = %+v, %v, want opened fixture path %q and title Ветер", recents, err, path)
	}
}

func TestLibraryScreenWideGroupTitleAlignsResultsBorder(t *testing.T) {
	r := AppPresenter{}
	theme := r.activeTheme()
	for _, tc := range []struct {
		name       string
		width      int
		titleCells string
		gap        int
	}{
		{
			name:       "preserves both glyphs",
			width:      24,
			titleCells: "[Books: 漢 字 ]",
			gap:        9,
		},
		{
			name:       "clips at wide glyph boundary",
			width:      12,
			titleCells: "[Books: 漢 ",
			gap:        0,
		},
		{
			name:       "leaves gap where next wide glyph cannot fit",
			width:      13,
			titleCells: "[Books: 漢 ",
			gap:        1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newLibraryScreenGUI(t)
			screen := &LibrarySearchPresenter{Group: &LibraryGroupView{Name: "漢字"}}
			if err := DrawLibraryResultsPane(g, theme, screen, 2, 4, tc.width, 6); err != nil {
				t.Fatal(err)
			}
			frame, err := g.View(LibraryResultsView + "-frame")
			if err != nil {
				t.Fatal(err)
			}
			// Inspect the rendered frame cells, not the title string passed to dialogPane.
			want := []rune("╭" + tc.titleCells)
			want = append(want, []rune(strings.Repeat("─", tc.gap))...)
			want = append(want, '╮')
			got := []rune(libraryFormRow(frame, 0))
			if len(got) != tc.width || !slices.Equal(got, want) {
				t.Errorf("results frame top row cells = %q (%d cells), want %q (%d cells)",
					string(got), len(got), string(want), tc.width)
			}
		})
	}
}

func TestLibraryScreenSmallTerminalShowsEnglishMessage(t *testing.T) {
	r := AppPresenter{opener: bookDialog{BookLibrariesPresenter: LibrariesPresenter{Libraries: []library.RegistryEntry{{
		Name: "Fixture",
		Path: t.TempDir(),
	}}, LibrariesList: OpenList{}},
		Active:      true,
		Destination: LibraryDialog,
	}}
	if err := terminalForTest(&r).openLibraryScreen(&gocui.Gui{}); err != nil {
		t.Fatalf("openLibraryScreen in too-small terminal: %v", err)
	}
	if r.libraryScreen != nil {
		t.Fatalf("too-small terminal opened library screen %+v", r.libraryScreen)
	}
	if r.opener.Message() != "Enlarge the terminal" {
		t.Fatalf("too-small terminal message = %q, want %q", r.opener.Message(), "Enlarge the terminal")
	}
	if !r.opener.Active || r.opener.Destination != LibraryDialog {
		t.Fatalf("too-small terminal changed dialog: %+v", r.opener)
	}
}

func TestLibraryScreenCompactSearchPrefixUsesFind(t *testing.T) {
	r := AppPresenter{}
	theme := r.activeTheme()
	g := newLibraryScreenGUI(t)
	screen := &LibrarySearchPresenter{Mode: LibrarySearchAll, Order: LibraryDefaultOrder, Query: "x"}
	if err := terminalForTest(&r).drawLibrarySearchPane(g, theme, screen, 0, 0, LibraryScreenMinWidth); err != nil {
		t.Fatalf("draw compact search pane: %v", err)
	}
	input, err := g.View(LibrarySearchPane)
	if err != nil {
		t.Fatal(err)
	}
	row := strings.TrimRight(libraryFormRow(input, 0), " ")
	if row != " Find: x" {
		t.Errorf("compact search input row = %q, want %q", row, " Find: x")
	}
	if strings.Contains(row, "Search:") {
		t.Errorf("compact search input row = %q, want Find: instead of Search:", row)
	}
}

func TestLibraryScreenStatusMessagesAreEnglish(t *testing.T) {
	r := AppPresenter{}
	theme := r.activeTheme()
	for _, tc := range []struct {
		name           string
		screen         *LibrarySearchPresenter
		want           string
		absent         []string
		wantFrameTitle string
	}{
		{
			name:           "pending",
			screen:         &LibrarySearchPresenter{Mode: LibrarySearchAll, Order: LibraryDefaultOrder, Query: "x", Pending: true},
			want:           "Searching…",
			absent:         []string{"Поиск…", "Loading"},
			wantFrameTitle: "[Books]",
		},
		{
			name:           "no results",
			screen:         &LibrarySearchPresenter{Mode: LibrarySearchAll, Order: LibraryDefaultOrder, Query: "x"},
			want:           "No results",
			absent:         []string{"Ничего не найдено"},
			wantFrameTitle: "[Books]",
		},
		{
			name: "group no results",
			screen: &LibrarySearchPresenter{
				Mode:  LibrarySearchAuthors,
				Order: LibraryDefaultOrder,
				Query: "x",
				Group: &LibraryGroupView{Name: "Автор"},
			},
			want:           "No results",
			absent:         []string{"Ничего не найдено"},
			wantFrameTitle: "[Books: Автор]",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newLibraryScreenGUI(t)
			if err := DrawLibraryResultsPane(g, theme, tc.screen, 2, 4, 40, 6); err != nil {
				t.Fatalf("draw results pane: %v", err)
			}
			view, err := g.View(LibraryResultsView)
			if err != nil {
				t.Fatal(err)
			}
			rendered := strings.Join(view.BufferLines(), "\n")
			if !strings.Contains(rendered, tc.want) {
				t.Errorf("results pane = %q, want %q", rendered, tc.want)
			}
			for _, absent := range tc.absent {
				if strings.Contains(rendered, absent) {
					t.Errorf("results pane = %q, must not contain %q", rendered, absent)
				}
			}
			frame, err := g.View(LibraryResultsView + "-frame")
			if err != nil {
				t.Fatal(err)
			}
			if top := libraryFormRow(frame, 0); !strings.Contains(top, tc.wantFrameTitle) {
				t.Errorf("results frame = %q, want title %q", top, tc.wantFrameTitle)
			}
		})
	}
}

func TestTC07_LibraryScreenShowsResultLimit(t *testing.T) {
	r := AppPresenter{}
	theme := r.activeTheme()
	entriesFor := func(count int) []library.Entry {
		entries := make([]library.Entry, count)
		for i := 0; i < count; i++ {
			entries[i] = library.Entry{
				ID:       library.EntryID{Source: "stub", Key: fmt.Sprintf("book-%03d.fb2", i)},
				Metadata: book.Metadata{Title: fmt.Sprintf("Book %03d", i)},
			}
		}
		return entries
	}
	namesFor := func(count int) []string {
		names := make([]string, count)
		for i := 0; i < count; i++ {
			names[i] = fmt.Sprintf("Name %03d", i)
		}
		return names
	}
	booksAtLimit := entriesFor(library.SearchResultLimit)
	booksBelowLimit := entriesFor(library.SearchResultLimit - 1)
	namesAtLimit := namesFor(library.SearchResultLimit)
	namesBelowLimit := namesFor(library.SearchResultLimit - 1)
	warning := library.IndexStatus{SkippedINPXFiles: 1, SkippedINPXRows: 2}
	renderTitle := func(t *testing.T, screen *LibrarySearchPresenter) string {
		t.Helper()
		g := newLibraryScreenGUI(t)
		if err := DrawLibraryResultsPane(g, theme, screen, 2, 4, 80, 6); err != nil {
			t.Fatalf("draw results pane: %v", err)
		}
		frame, err := g.View(LibraryResultsView + "-frame")
		if err != nil {
			t.Fatal(err)
		}
		return libraryFormRow(frame, 0)
	}
	modes := []struct {
		name    string
		mode    LibrarySearchMode
		books   []library.Entry
		names   []string
		section string
	}{
		{name: "all", mode: LibrarySearchAll, books: booksAtLimit, section: "Books"},
		{name: "title", mode: LibrarySearchTitles, books: booksAtLimit, section: "Books"},
		{name: "authors", mode: LibrarySearchAuthors, names: namesAtLimit, section: "Authors"},
		{name: "series", mode: LibrarySearchSeries, names: namesAtLimit, section: "Series"},
	}
	topLevelScreen := func(mode LibrarySearchMode, books []library.Entry, names []string) *LibrarySearchPresenter {
		return &LibrarySearchPresenter{
			Mode:    mode,
			Order:   LibraryDefaultOrder,
			Query:   "query",
			Results: LibrarySearchResult{Books: books, Names: names, Total: len(books)},
		}
	}

	t.Run("completed at limit", func(t *testing.T) {
		for _, tc := range modes {
			t.Run(tc.name, func(t *testing.T) {
				screen := topLevelScreen(tc.mode, tc.books, tc.names)
				wantPrefix := "╭[" + tc.section + "] Limit: 500"
				if tc.books != nil {
					wantPrefix = "╭[Books] 500"
				}
				got := renderTitle(t, screen)
				if !strings.HasPrefix(got, wantPrefix) {
					t.Errorf("results frame = %q, want prefix %q", got, wantPrefix)
				}
				if tc.books != nil && strings.Contains(got, "Limit:") {
					t.Errorf("book results frame = %q, must not show Limit: 500", got)
				}
			})
		}
	})

	t.Run("below limit", func(t *testing.T) {
		for _, tc := range modes {
			t.Run(tc.name, func(t *testing.T) {
				var books []library.Entry
				var names []string
				if tc.books != nil {
					books = booksBelowLimit
				}
				if tc.names != nil {
					names = namesBelowLimit
				}
				screen := topLevelScreen(tc.mode, books, names)
				got := renderTitle(t, screen)
				wantPrefix := "╭[" + tc.section + "]"
				if tc.books != nil {
					wantPrefix = "╭[Books] 499"
				}
				if !strings.HasPrefix(got, wantPrefix) {
					t.Errorf("results frame = %q, want prefix %q", got, wantPrefix)
				}
				if strings.Contains(got, "Limit:") {
					t.Errorf("results frame = %q, must not show a limit below the bound", got)
				}
			})
		}
	})

	t.Run("completed at limit with INPX warning", func(t *testing.T) {
		for _, tc := range modes {
			t.Run(tc.name, func(t *testing.T) {
				screen := topLevelScreen(tc.mode, tc.books, tc.names)
				screen.Results.Status = warning
				wantPrefix := fmt.Sprintf("╭[!] [%s] Limit: 500 INPX: 1 files, 2 rows skipped", tc.section)
				if tc.books != nil {
					wantPrefix = "╭[!] [Books] 500 INPX: 1 files, 2 rows skipped"
				}
				if got := renderTitle(t, screen); !strings.HasPrefix(got, wantPrefix) {
					t.Errorf("results frame = %q, want prefix %q", got, wantPrefix)
				}
			})
		}
	})

	t.Run("INPX warning below limit", func(t *testing.T) {
		screen := topLevelScreen(LibrarySearchAll, booksBelowLimit, nil)
		screen.Results.Status = warning
		got := renderTitle(t, screen)
		if wantPrefix := "╭[!] [Books] 499 INPX: 1 files, 2 rows skipped"; !strings.HasPrefix(got, wantPrefix) {
			t.Errorf("results frame = %q, want prefix %q", got, wantPrefix)
		}
		if strings.Contains(got, "Limit: 500") {
			t.Errorf("results frame = %q, must not show a limit below the bound", got)
		}
	})

	t.Run("groups never show limit", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			mode   LibrarySearchMode
			count  int
			status library.IndexStatus
			want   string
		}{
			{name: "500 rows", mode: LibrarySearchAuthors, count: library.SearchResultLimit, want: "╭[Books: Group] 500"},
			{name: "more than 500 rows", mode: LibrarySearchSeries, count: library.SearchResultLimit + 20, want: "╭[Books: Group] 520"},
			{name: "with INPX warning", mode: LibrarySearchAuthors, count: library.SearchResultLimit + 20, status: warning, want: "╭[!] [Books: Group] 520 INPX: 1 files, 2 rows skipped"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				screen := &LibrarySearchPresenter{
					Mode:  tc.mode,
					Order: LibraryDefaultOrder,
					Query: "query",
					Group: &LibraryGroupView{Name: "Group"},
					Results: LibrarySearchResult{
						Books:  entriesFor(tc.count),
						Total:  tc.count,
						Status: tc.status,
					},
				}
				got := renderTitle(t, screen)
				if !strings.HasPrefix(got, tc.want) {
					t.Errorf("results frame = %q, want prefix %q", got, tc.want)
				}
				if strings.Contains(got, "Limit:") {
					t.Errorf("group results frame = %q, must not show a limit", got)
				}
			})
		}
	})

	t.Run("pending and errored hide limit", func(t *testing.T) {
		for _, tc := range modes {
			for _, state := range []struct {
				name     string
				pending  bool
				err      error
				indexErr error
			}{
				{name: "pending", pending: true},
				{name: "search error", err: errors.New("search failed")},
				{name: "index error", indexErr: errors.New("index failed")},
			} {
				t.Run(tc.name+"/"+state.name, func(t *testing.T) {
					screen := topLevelScreen(tc.mode, tc.books, tc.names)
					screen.Pending = state.pending
					screen.Results.Err = state.err
					screen.IndexErr = state.indexErr
					got := renderTitle(t, screen)
					wantPrefix := "╭[" + tc.section + "]"
					if !strings.HasPrefix(got, wantPrefix) {
						t.Errorf("results frame = %q, want prefix %q", got, wantPrefix)
					}
					if strings.Contains(got, "Limit:") {
						t.Errorf("results frame = %q, must not show a limit while pending or errored", got)
					}
					if tc.books != nil && strings.Contains(got, " 500") {
						t.Errorf("results frame = %q, must not show a book count while pending or errored", got)
					}
				})
			}
		}
	})
}

type libraryScreenLookupEvent struct {
	kind string
	name string
	ctx  context.Context
}

type libraryScreenCallLog struct {
	mu    sync.Mutex
	calls []string
}

func (log *libraryScreenCallLog) add(call string) {
	log.mu.Lock()
	defer log.mu.Unlock()
	log.calls = append(log.calls, call)
}

func (log *libraryScreenCallLog) list() []string {
	log.mu.Lock()
	defer log.mu.Unlock()
	return slices.Clone(log.calls)
}

func libraryScreenTestSource(
	log *libraryScreenCallLog,
	events chan<- libraryScreenLookupEvent,
	lookup func(context.Context, string, string) ([]library.Entry, error),
	open func(context.Context, library.EntryID) (*book.Book, book.Location, error),
) libraryScreenSourceStub {
	lookupMethod := func(kind string) func(context.Context, string) ([]library.Entry, error) {
		return func(ctx context.Context, name string) ([]library.Entry, error) {
			log.add(kind + ":" + name)
			if events != nil {
				events <- libraryScreenLookupEvent{kind: kind, name: name, ctx: ctx}
			}
			if lookup == nil {
				return nil, nil
			}
			return lookup(ctx, kind, name)
		}
	}
	searchNames := func(label string) func(context.Context, string) ([]string, error) {
		return func(_ context.Context, query string) ([]string, error) {
			log.add(label + ":" + query)
			return nil, nil
		}
	}
	findBooks := func(ctx context.Context, text string, scope library.BookScope, order library.BookOrder) ([]library.Entry, int, error) {
		switch scope {
		case library.BookScopeAll:
			log.add("search-all:" + text)
			return nil, 0, nil
		case library.BookScopeTitle:
			log.add("search-titles:" + text)
			return nil, 0, nil
		case library.BookScopeAuthor:
			entries, err := lookupMethod("author")(ctx, text)
			return entries, len(entries), err
		case library.BookScopeSeries:
			entries, err := lookupMethod("series")(ctx, text)
			return entries, len(entries), err
		default:
			log.add(fmt.Sprintf("unknown-scope-%d:%s", scope, text))
			return nil, 0, nil
		}
	}
	findGroupBooks := func(ctx context.Context, query, name string, scope library.BookScope, order library.BookOrder) ([]library.Entry, int, error) {
		kind := "author"
		if scope == library.BookScopeSeries {
			kind = "series"
		}
		log.add(kind + "-filter:" + name + ":" + query)
		if events != nil {
			events <- libraryScreenLookupEvent{kind: kind + "-filter", name: name, ctx: ctx}
		}
		if lookup == nil {
			return nil, 0, nil
		}
		entries, err := lookup(ctx, kind, name)
		return entries, len(entries), err
	}
	return libraryScreenSourceStub{
		findBooks:      findBooks,
		findGroupBooks: findGroupBooks,
		author:         searchNames("search-authors"),
		series:         searchNames("search-series"),
		open: func(ctx context.Context, id library.EntryID) (*book.Book, book.Location, error) {
			log.add("open:" + string(id.Source) + ":" + id.Key)
			if open == nil {
				return nil, book.Location{}, errors.New("unexpected OpenWithLocation")
			}
			return open(ctx, id)
		},
	}
}

func isolateLibraryScreenHistory(t *testing.T) {
	t.Helper()
	state := t.TempDir()
	for _, key := range []string{"XDG_STATE_HOME", "LOCALAPPDATA", "HOME", "USERPROFILE"} {
		t.Setenv(key, state)
	}
}

func newLibraryScreenGUI(t *testing.T) *gocui.Gui {
	t.Helper()
	g := &gocui.Gui{}
	for _, name := range []string{"status", OpenView} {
		if _, err := g.SetView(name, 0, 0, 8, 3); err != nil && err != gocui.ErrUnknownView {
			t.Fatal(err)
		}
	}
	return g
}

func TestTC08_LibraryScreenGroupsBooksByExactName(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mode   LibrarySearchMode
		lookup string
	}{
		{name: "author", mode: LibrarySearchAuthors, lookup: "author"},
		{name: "series", mode: LibrarySearchSeries, lookup: "series"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolateLibraryScreenHistory(t)
			const query = "запрос"
			const selectedName = "Целевое имя"
			names := []string{"Первый", selectedName, "Последний"}
			books := make([]library.Entry, 26)
			for i := range books {
				key := fmt.Sprintf("%s-%02d.fb2", tc.lookup, i)
				books[i] = library.Entry{
					ID:       library.EntryID{Source: "stub", Key: key},
					Metadata: book.Metadata{Title: fmt.Sprintf("Книга %02d", i)},
				}
			}
			log := &libraryScreenCallLog{}
			events := make(chan libraryScreenLookupEvent, 2)
			openedPath := filepath.Join(t.TempDir(), "opened.fb2")
			openedBook := &book.Book{
				Title:   "Открытая книга",
				Authors: []string{"Автор"},
				Contents: []book.Block{{
					Kind:    book.Paragraph,
					Inlines: []book.Inline{{Kind: book.Text, Text: "Текст книги"}},
				}},
			}
			source := libraryScreenTestSource(log, events,
				func(_ context.Context, _ string, _ string) ([]library.Entry, error) {
					return books, nil
				},
				func(_ context.Context, id library.EntryID) (*book.Book, book.Location, error) {
					if id.Source != "stub" || !strings.HasPrefix(id.Key, tc.lookup+"-") {
						t.Errorf("OpenWithLocation called with unexpected id %+v", id)
					}
					return openedBook, book.Location{Path: openedPath}, nil
				},
			)
			parentSelection := OpenList{Selected: 1, Top: 0}
			screen := &LibrarySearchPresenter{
				Source:    source,
				Mode:      tc.mode,
				Order:     LibraryDefaultOrder,
				Query:     query,
				Results:   LibrarySearchResult{Names: names},
				Selection: parentSelection,
				OpenErr:   errors.New("старая ошибка"),
			}
			defer screen.CancelSearch()
			callbacks := make(chan func(), 2)
			screen.OpenGroup(func(apply func()) { callbacks <- apply })

			if screen.Group == nil || screen.Group.Name != selectedName {
				t.Fatalf("opened group = %+v, want %q", screen.Group, selectedName)
			}
			if screen.Group.ParentSelection != parentSelection {
				t.Errorf("saved parent selection = %+v, want %+v", screen.Group.ParentSelection, parentSelection)
			}
			if len(screen.Group.ParentResults.Names) != len(names) || screen.Group.ParentResults.Err != nil ||
				&screen.Group.ParentResults.Names[0] != &names[0] {
				t.Errorf("saved parent results = %+v, want the original names slice", screen.Group.ParentResults)
			}
			if !screen.Pending || len(screen.Results.Books) != 0 || len(screen.Results.Names) != 0 ||
				screen.Results.Err != nil || screen.OpenErr != nil || screen.Selection != (OpenList{}) {
				t.Fatalf("group start left pending=%t, results=%+v, openErr=%v, selection=%+v",
					screen.Pending, screen.Results, screen.OpenErr, screen.Selection)
			}

			event := receiveLibraryScreenEvent(t, events)
			if event.kind != tc.lookup || event.name != selectedName {
				t.Fatalf("group lookup call = %s:%q, want %s:%q", event.kind, event.name, tc.lookup, selectedName)
			}
			if event.ctx == nil {
				t.Fatal("group lookup used nil context")
			}
			apply := receiveLibraryScreenEvent(t, callbacks)
			if !screen.Pending || len(screen.Results.Books) != 0 {
				t.Fatal("group result mutated state before its queued callback ran")
			}
			apply()
			if screen.Pending || screen.Results.Err != nil || !reflect.DeepEqual(screen.Results.Books, books) ||
				screen.Selection != (OpenList{}) || screen.Group == nil || screen.Group.Name != selectedName {
				t.Fatalf("applied group result: pending=%t results=%+v selection=%+v group=%+v",
					screen.Pending, screen.Results, screen.Selection, screen.Group)
			}
			if got := log.list(); !slices.Equal(got, []string{tc.lookup + ":" + selectedName}) {
				t.Fatalf("group calls = %q, want only %s:%q", got, tc.lookup, selectedName)
			}

			for i := range books {
				if i > 0 {
					screen.Move(1)
				}
				entry, ok := screen.SelectedBook()
				if !ok || entry.ID != books[i].ID {
					t.Fatalf("selected book %d = %v (%t), want %v", i, entry.ID, ok, books[i].ID)
				}
			}
			screen.Move(1)
			if screen.Selection.Selected != len(books)-1 {
				t.Errorf("moving past the end selected %d, want %d", screen.Selection.Selected, len(books)-1)
			}
			screen.Move(-len(books) - 5)
			if entry, ok := screen.SelectedBook(); !ok || entry.ID != books[0].ID {
				t.Fatalf("moving to first selected %v (%t), want %v", entry.ID, ok, books[0].ID)
			}
			screen.Move(len(books) + 5)
			last := books[len(books)-1]
			if entry, ok := screen.SelectedBook(); !ok || entry.ID != last.ID {
				t.Fatalf("selected book before opening = %v (%t), want %v", entry.ID, ok, last.ID)
			}

			libraries := []library.RegistryEntry{{Name: "Библиотека", Path: "/library"}}
			r := AppPresenter{Reader: Reader{Loaded: true},
				bookPath: "previous.fb2",

				opener: bookDialog{BookLibrariesPresenter: LibrariesPresenter{Libraries: libraries, LibrariesList: OpenList{Selected: 0, Top: 0}},
					Active: true, Destination: LibraryDialog,
				},
				libraryScreen: screen,
			}
			g := newLibraryScreenGUI(t)
			activateLibraryBookFromMenu(t, &r, g)
			if r.session != nil {
				defer r.session.Close()
			}
			if got := log.list(); !slices.Equal(got, []string{tc.lookup + ":" + selectedName, "open:stub:" + last.ID.Key}) {
				t.Fatalf("calls after opening = %q, want lookup then open %q", got, last.ID.Key)
			}
			if r.libraryScreen != nil || r.opener.Active || !r.Loaded || r.bookPath != openedPath ||
				len(r.SourceLines) == 0 || !strings.Contains(r.bookLabel, "Открытая книга") ||
				!slices.Equal(r.opener.Libraries, libraries) ||
				g.CurrentView() == nil || g.CurrentView().Name() != "status" {
				t.Fatalf("opening group book left path=%q, loaded=%t, lines=%d, label=%q, screen=%+v, dialog=%+v, focus=%v",
					r.bookPath, r.Loaded, len(r.SourceLines), r.bookLabel, r.libraryScreen, r.opener, g.CurrentView())
			}
			recents, err := history.Recents()
			if err != nil || len(recents) != 1 || recents[0].Path != openedPath ||
				recents[0].Title != "Открытая книга" || recents[0].Author != "Автор" {
				t.Fatalf("reading history = %+v, %v, want opened group book at %q", recents, err, openedPath)
			}
		})
	}

	t.Run("enter opens selected group", func(t *testing.T) {
		names := []string{"Первый", "Целевой"}
		for _, tc := range []struct {
			name   string
			mode   LibrarySearchMode
			lookup string
		}{
			{name: "author", mode: LibrarySearchAuthors, lookup: "author"},
			{name: "series", mode: LibrarySearchSeries, lookup: "series"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				log := &libraryScreenCallLog{}
				events := make(chan libraryScreenLookupEvent, 2)
				source := libraryScreenTestSource(log, events,
					func(context.Context, string, string) ([]library.Entry, error) { return nil, nil },
					nil,
				)
				screen := &LibrarySearchPresenter{
					Source:    source,
					Mode:      tc.mode,
					Order:     LibraryDefaultOrder,
					Query:     "з",
					Results:   LibrarySearchResult{Names: names},
					Selection: OpenList{Selected: 1},
				}
				defer screen.CancelSearch()
				r := AppPresenter{libraryScreen: screen}
				if err := terminalForTest(&r).openLibraryResult(nil); err != nil {
					t.Fatal(err)
				}
				if screen.Group == nil || screen.Group.Name != names[1] || !screen.Pending {
					t.Fatalf("Enter on selected name left group=%+v pending=%t", screen.Group, screen.Pending)
				}
				event := receiveLibraryScreenEvent(t, events)
				if event.kind != tc.lookup || event.name != names[1] {
					t.Fatalf("Enter lookup = %s:%q, want %s:%q", event.kind, event.name, tc.lookup, names[1])
				}
			})
		}
	})
}

func TestTC09_LibraryScreenGroupEscapeRestoresParentState(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mode   LibrarySearchMode
		lookup string
	}{
		{name: "author", mode: LibrarySearchAuthors, lookup: "author"},
		{name: "series", mode: LibrarySearchSeries, lookup: "series"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const query = "имя"
			names := []string{"Первый", "Второй", "Третий", "Целевой"}
			groupBooks := []library.Entry{
				{ID: library.EntryID{Source: "stub", Key: "group-0.fb2"}},
				{ID: library.EntryID{Source: "stub", Key: "group-1.fb2"}},
				{ID: library.EntryID{Source: "stub", Key: "group-2.fb2"}},
			}
			parent := LibrarySearchResult{Names: names}
			parentSelection := OpenList{Selected: 2, Top: 1}
			const parentOrder = library.BookOrderTitle
			const parentFocused = true
			log := &libraryScreenCallLog{}
			events := make(chan libraryScreenLookupEvent, 2)
			source := libraryScreenTestSource(log, events,
				func(context.Context, string, string) ([]library.Entry, error) { return groupBooks, nil },
				nil,
			)
			screen := &LibrarySearchPresenter{
				Source:         source,
				Mode:           tc.mode,
				Order:          parentOrder,
				Query:          query,
				Results:        parent,
				Selection:      parentSelection,
				ResultsFocused: parentFocused,
			}
			defer screen.CancelSearch()
			r := AppPresenter{
				opener: bookDialog{BookLibrariesPresenter: LibrariesPresenter{Libraries: []library.RegistryEntry{{Name: "Lib", Path: "/lib"}}, LibrariesList: OpenList{Selected: 3, Top: 2}},
					Active: true, Destination: LibraryDialog,
				},
				libraryScreen: screen,
			}
			callbacks := make(chan func(), 2)
			screen.OpenGroup(func(apply func()) { callbacks <- apply })
			if screen.Group == nil || screen.Group.Name != names[2] ||
				screen.Group.Scope != scopeForMode(tc.mode) ||
				screen.Group.ParentMode != tc.mode || screen.Group.ParentQuery != query ||
				screen.Group.ParentOrder != parentOrder || screen.Group.ParentResultsFocused != parentFocused ||
				screen.Group.ParentSelection != parentSelection ||
				!slices.Equal(screen.Group.ParentResults.Names, names) ||
				screen.Group.ParentResults.Err != nil {
				t.Fatalf("opened group = %+v, want %q with saved name results and parent state", screen.Group, names[2])
			}
			if screen.Query != "" || screen.Mode != LibrarySearchAll || screen.ResultsFocused || !screen.Pending ||
				screen.Selection != (OpenList{}) {
				t.Fatalf("group open left query=%q mode=%v focused=%t pending=%t selection=%+v",
					screen.Query, screen.Mode, screen.ResultsFocused, screen.Pending, screen.Selection)
			}
			event := receiveLibraryScreenEvent(t, events)
			if event.kind != tc.lookup || event.name != names[2] || event.ctx == nil {
				t.Fatalf("group lookup = %s:%q ctx nil=%t, want %s:%q", event.kind, event.name, event.ctx == nil, tc.lookup, names[2])
			}
			receiveLibraryScreenEvent(t, callbacks)()
			if screen.Pending || screen.Results.Err != nil || !reflect.DeepEqual(screen.Results.Books, groupBooks) {
				t.Fatalf("group result = %+v pending=%t, want %+v", screen.Results, screen.Pending, groupBooks)
			}

			queryBefore, modeBefore := screen.Query, screen.Mode
			for _, step := range []int{1, -1} {
				screen.SwitchMode(step)
				if screen.Query != queryBefore || screen.Mode != modeBefore ||
					!reflect.DeepEqual(screen.Results.Books, groupBooks) || screen.Results.Err != nil ||
					screen.Pending || screen.Timer != nil || screen.Cancel != nil || screen.Group == nil ||
					screen.Group.Name != names[2] || screen.Group.Scope != scopeForMode(tc.mode) {
					t.Fatalf("mode switch %d inside group changed query=%q mode=%v pending=%t results=%+v timer=%v cancel=%v group=%+v",
						step, screen.Query, screen.Mode, screen.Pending, screen.Results, screen.Timer, screen.Cancel, screen.Group)
				}
			}
			screen.Move(1)
			if entry, ok := screen.SelectedBook(); !ok || entry.ID != groupBooks[1].ID {
				t.Fatalf("moving in group selected %v (%t), want %v", entry.ID, ok, groupBooks[1].ID)
			}
			screen.OpenErr = errors.New("failed to open group book")
			if got := log.list(); !slices.Equal(got, []string{tc.lookup + ":" + names[2]}) {
				t.Fatalf("calls before Esc = %q, want %s:%q", got, tc.lookup, names[2])
			}

			if err := terminalForTest(&r).escapeLibraryScreen(nil); err != nil {
				t.Fatal(err)
			}
			if screen.Group != nil || screen.Pending || screen.OpenErr != nil || screen.Timer != nil ||
				screen.Mode != tc.mode || screen.Query != query ||
				screen.Selection != parentSelection || screen.Results.Err != nil ||
				screen.Order != parentOrder || screen.ResultsFocused != parentFocused ||
				!slices.Equal(screen.Results.Names, names) || len(screen.Results.Books) != 0 {
				t.Fatalf("first Esc left group=%+v pending=%t openErr=%v mode=%v query=%q selection=%+v order=%d focused=%t results=%+v",
					screen.Group, screen.Pending, screen.OpenErr, screen.Mode, screen.Query, screen.Selection,
					screen.Order, screen.ResultsFocused, screen.Results)
			}
			if r.libraryScreen != screen {
				t.Fatal("group Esc closed the whole library screen")
			}
			if got := log.list(); !slices.Equal(got, []string{tc.lookup + ":" + names[2]}) {
				t.Fatalf("first Esc ran another search: calls = %q", got)
			}

			g := newLibraryScreenGUI(t)
			if err := terminalForTest(&r).escapeLibraryScreen(g); err != nil {
				t.Fatal(err)
			}
			if r.libraryScreen != nil || !r.opener.Active || r.opener.Destination != LibraryDialog ||
				r.opener.LibrariesList != (OpenList{Selected: 3, Top: 2}) || g.Cursor ||
				g.CurrentView() == nil || g.CurrentView().Name() != OpenView {
				t.Fatalf("second Esc left screen=%+v dialog=%+v cursor=%t focus=%v",
					r.libraryScreen, r.opener, g.Cursor, g.CurrentView())
			}
			if got := log.list(); !slices.Equal(got, []string{tc.lookup + ":" + names[2]}) {
				t.Fatalf("second Esc ran another search: calls = %q", got)
			}
		})
	}
}

func TestTC10_LibraryScreenDiscardsStaleGroupCallback(t *testing.T) {
	names := []string{"Первый", "Второй"}
	firstBooks := []library.Entry{
		{ID: library.EntryID{Source: "stub", Key: "first-0.fb2"}},
		{ID: library.EntryID{Source: "stub", Key: "first-1.fb2"}},
	}
	secondBooks := []library.Entry{
		{ID: library.EntryID{Source: "stub", Key: "second-0.fb2"}},
		{ID: library.EntryID{Source: "stub", Key: "second-1.fb2"}},
	}
	log := &libraryScreenCallLog{}
	events := make(chan libraryScreenLookupEvent, 4)
	source := libraryScreenTestSource(log, events,
		func(_ context.Context, _ string, name string) ([]library.Entry, error) {
			switch name {
			case names[0]:
				return firstBooks, nil
			case names[1]:
				return secondBooks, nil
			default:
				return nil, fmt.Errorf("unexpected name %q", name)
			}
		},
		nil,
	)
	screen := &LibrarySearchPresenter{
		Source:    source,
		Mode:      LibrarySearchAuthors,
		Order:     LibraryDefaultOrder,
		Query:     "имя",
		Results:   LibrarySearchResult{Names: names},
		Selection: OpenList{},
	}
	defer screen.CancelSearch()
	r := AppPresenter{
		opener: bookDialog{BookLibrariesPresenter: LibrariesPresenter{Libraries: []library.RegistryEntry{{Name: "Lib", Path: "/lib"}}, LibrariesList: OpenList{}},
			Active: true, Destination: LibraryDialog,
		},
		libraryScreen: screen,
	}
	callbacks := make(chan func(), 4)
	screen.OpenGroup(func(apply func()) { callbacks <- apply })
	if screen.Group == nil || screen.Group.Name != names[0] || !screen.Pending {
		t.Fatalf("first group = %+v pending=%t", screen.Group, screen.Pending)
	}
	firstEvent := receiveLibraryScreenEvent(t, events)
	if firstEvent.kind != "author" || firstEvent.name != names[0] || firstEvent.ctx == nil {
		t.Fatalf("first lookup = %s:%q ctx nil=%t", firstEvent.kind, firstEvent.name, firstEvent.ctx == nil)
	}
	firstApply := receiveLibraryScreenEvent(t, callbacks)
	if !screen.Pending || len(screen.Results.Books) != 0 {
		t.Fatal("first queued callback applied before delivery")
	}

	if err := terminalForTest(&r).escapeLibraryScreen(nil); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(firstEvent.ctx.Err(), context.Canceled) {
		t.Fatalf("Esc left first lookup context err = %v, want context.Canceled", firstEvent.ctx.Err())
	}
	if screen.Group != nil || screen.Pending || !slices.Equal(screen.Results.Names, names) ||
		screen.Selection != (OpenList{}) || len(screen.Results.Books) != 0 {
		t.Fatalf("Esc while pending left group=%+v pending=%t results=%+v selection=%+v",
			screen.Group, screen.Pending, screen.Results, screen.Selection)
	}

	screen.Move(1)
	if screen.Selection.Selected != 1 {
		t.Fatalf("selection after moving to second name = %d, want 1", screen.Selection.Selected)
	}
	screen.OpenGroup(func(apply func()) { callbacks <- apply })
	if screen.Group == nil || screen.Group.Name != names[1] || !screen.Pending ||
		len(screen.Results.Names) != 0 || len(screen.Results.Books) != 0 {
		t.Fatalf("second group = %+v pending=%t results=%+v", screen.Group, screen.Pending, screen.Results)
	}
	secondEvent := receiveLibraryScreenEvent(t, events)
	if secondEvent.kind != "author" || secondEvent.name != names[1] || secondEvent.ctx == nil {
		t.Fatalf("second lookup = %s:%q ctx nil=%t", secondEvent.kind, secondEvent.name, secondEvent.ctx == nil)
	}
	secondApply := receiveLibraryScreenEvent(t, callbacks)
	firstApply()
	if screen.Group == nil || screen.Group.Name != names[1] || !screen.Pending ||
		len(screen.Results.Books) != 0 || len(screen.Results.Names) != 0 || secondEvent.ctx.Err() != nil {
		t.Fatalf("stale callback changed active lookup: group=%+v pending=%t results=%+v second ctx err=%v",
			screen.Group, screen.Pending, screen.Results, secondEvent.ctx.Err())
	}
	secondApply()
	if screen.Group == nil || screen.Group.Name != names[1] || screen.Pending ||
		screen.Results.Err != nil || !reflect.DeepEqual(screen.Results.Books, secondBooks) ||
		screen.Selection != (OpenList{}) {
		t.Fatalf("latest group result = %+v group=%+v pending=%t selection=%+v",
			screen.Results, screen.Group, screen.Pending, screen.Selection)
	}
	if entry, ok := screen.SelectedBook(); !ok || entry.ID != secondBooks[0].ID {
		t.Fatalf("selected book = %v (%t), want %v", entry.ID, ok, secondBooks[0].ID)
	}
	screen.Move(1)
	if entry, ok := screen.SelectedBook(); !ok || entry.ID != secondBooks[1].ID {
		t.Fatalf("second selected book = %v (%t), want %v", entry.ID, ok, secondBooks[1].ID)
	}
	if got := log.list(); !slices.Equal(got, []string{"author:" + names[0], "author:" + names[1]}) {
		t.Fatalf("calls = %q, want first canceled lookup then second", got)
	}
}

func TestTC11_LibraryScreenRejectsEmptyErrorAndInvalidGroups(t *testing.T) {
	t.Run("invalid name selections", func(t *testing.T) {
		searchErr := errors.New("failed name search")
		for _, tc := range []struct {
			name      string
			mode      LibrarySearchMode
			results   LibrarySearchResult
			selection OpenList
			pending   bool
		}{
			{name: "failed-author", mode: LibrarySearchAuthors, results: LibrarySearchResult{Names: []string{"Частичный"}, Err: searchErr}},
			{name: "failed-series", mode: LibrarySearchSeries, results: LibrarySearchResult{Names: []string{"Частичный"}, Err: searchErr}},
			{name: "pending-author", mode: LibrarySearchAuthors, results: LibrarySearchResult{Names: []string{"Частичный"}}, pending: true},
			{name: "pending-series", mode: LibrarySearchSeries, results: LibrarySearchResult{Names: []string{"Частичный"}}, pending: true},
			{name: "missing-author", mode: LibrarySearchAuthors, results: LibrarySearchResult{}},
			{name: "missing-series", mode: LibrarySearchSeries, results: LibrarySearchResult{Names: []string{}}},
			{name: "out-of-range-author", mode: LibrarySearchAuthors, results: LibrarySearchResult{Names: []string{"Only"}}, selection: OpenList{Selected: 1}},
			{name: "out-of-range-series", mode: LibrarySearchSeries, results: LibrarySearchResult{Names: []string{"Only"}}, selection: OpenList{Selected: 2, Top: 1}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				log := &libraryScreenCallLog{}
				events := make(chan libraryScreenLookupEvent, 2)
				source := libraryScreenTestSource(log, events, nil, nil)
				screen := &LibrarySearchPresenter{
					Source:    source,
					Mode:      tc.mode,
					Order:     LibraryDefaultOrder,
					Query:     "запрос",
					Results:   tc.results,
					Selection: tc.selection,
					Pending:   tc.pending,
				}
				var pendingCtx context.Context
				var pendingTimer *time.Timer
				if tc.pending {
					var cancel context.CancelFunc
					pendingCtx, cancel = context.WithCancel(context.Background())
					pendingTimer = time.AfterFunc(time.Hour, func() {})
					screen.Timer = pendingTimer
					screen.Cancel = cancel
					t.Cleanup(func() {
						cancel()
						pendingTimer.Stop()
					})
				}
				defer screen.CancelSearch()
				r := AppPresenter{Reader: Reader{Loaded: true},
					bookPath: "previous.fb2",

					opener: bookDialog{BookLibrariesPresenter: LibrariesPresenter{Libraries: []library.RegistryEntry{{Name: "Lib", Path: "/lib"}}, LibrariesList: OpenList{Selected: 0, Top: 0}},
						Active: true, Destination: LibraryDialog,
					},
					libraryScreen: screen,
				}
				callbacks := make(chan func(), 2)
				if err := terminalForTest(&r).openLibraryResult(nil); err != nil {
					t.Fatal(err)
				}
				screen.OpenGroup(func(apply func()) { callbacks <- apply })
				if screen.Group != nil || screen.Mode != tc.mode || screen.Query != "запрос" ||
					screen.Selection != tc.selection || screen.Pending != tc.pending ||
					!errors.Is(screen.Results.Err, tc.results.Err) ||
					!slices.Equal(screen.Results.Names, tc.results.Names) ||
					len(screen.Results.Books) != 0 || screen.Timer != pendingTimer {
					t.Fatalf("invalid selection changed screen: group=%+v mode=%v query=%q selection=%+v pending=%t results=%+v timer=%v",
						screen.Group, screen.Mode, screen.Query, screen.Selection, screen.Pending, screen.Results, screen.Timer)
				}
				if tc.pending && pendingCtx.Err() != nil {
					t.Fatalf("invalid selection canceled pending search context: %v", pendingCtx.Err())
				}
				select {
				case <-events:
					t.Fatal("invalid name selection started a lookup")
				default:
				}
				select {
				case <-callbacks:
					t.Fatal("invalid name selection enqueued a callback")
				default:
				}
				if got := log.list(); len(got) != 0 {
					t.Fatalf("invalid name selection made source calls %q", got)
				}
				if r.libraryScreen != screen || r.bookPath != "previous.fb2" || !r.Loaded ||
					!r.opener.Active || r.opener.Destination != LibraryDialog {
					t.Fatalf("invalid selection changed reader: screen=%+v path=%q loaded=%t dialog=%+v",
						r.libraryScreen, r.bookPath, r.Loaded, r.opener)
				}
			})
		}
	})

	t.Run("empty and error groups", func(t *testing.T) {
		lookupErr := errors.New("group lookup failed")
		partial := []library.Entry{{ID: library.EntryID{Source: "stub", Key: "partial.fb2"}}}
		for _, tc := range []struct {
			name   string
			mode   LibrarySearchMode
			lookup string
			books  []library.Entry
			err    error
		}{
			{name: "author-empty", mode: LibrarySearchAuthors, lookup: "author"},
			{name: "author-error-partial", mode: LibrarySearchAuthors, lookup: "author", books: partial, err: lookupErr},
			{name: "series-empty", mode: LibrarySearchSeries, lookup: "series"},
			{name: "series-error-partial", mode: LibrarySearchSeries, lookup: "series", books: partial, err: lookupErr},
		} {
			t.Run(tc.name, func(t *testing.T) {
				const query = "по"
				names := []string{"Первый", "Второй", "Третий"}
				parentSelection := OpenList{Selected: 1, Top: 1}
				log := &libraryScreenCallLog{}
				events := make(chan libraryScreenLookupEvent, 2)
				source := libraryScreenTestSource(log, events,
					func(_ context.Context, _ string, name string) ([]library.Entry, error) {
						if name != names[1] {
							t.Errorf("group lookup name = %q, want %q", name, names[1])
						}
						return tc.books, tc.err
					},
					nil,
				)
				screen := &LibrarySearchPresenter{
					Source:    source,
					Mode:      tc.mode,
					Order:     LibraryDefaultOrder,
					Query:     query,
					Results:   LibrarySearchResult{Names: names},
					Selection: parentSelection,
				}
				defer screen.CancelSearch()
				r := AppPresenter{Reader: Reader{Loaded: true},
					bookPath: "previous.fb2",

					opener: bookDialog{BookLibrariesPresenter: LibrariesPresenter{Libraries: []library.RegistryEntry{{Name: "Lib", Path: "/lib"}}, LibrariesList: OpenList{Selected: 2, Top: 1}},
						Active: true, Destination: LibraryDialog,
					},
					libraryScreen: screen,
				}
				callbacks := make(chan func(), 2)
				screen.OpenGroup(func(apply func()) { callbacks <- apply })
				if screen.Group == nil || screen.Group.Name != names[1] || !screen.Pending ||
					screen.Group.ParentSelection != parentSelection ||
					!slices.Equal(screen.Group.ParentResults.Names, names) {
					t.Fatalf("opened group = %+v pending=%t selection=%+v", screen.Group, screen.Pending, screen.Selection)
				}
				event := receiveLibraryScreenEvent(t, events)
				if event.kind != tc.lookup || event.name != names[1] || event.ctx == nil {
					t.Fatalf("group lookup = %s:%q ctx nil=%t, want %s:%q", event.kind, event.name, event.ctx == nil, tc.lookup, names[1])
				}
				receiveLibraryScreenEvent(t, callbacks)()
				if screen.Pending || !errors.Is(screen.Results.Err, tc.err) ||
					screen.Group == nil || screen.Group.Name != names[1] {
					t.Fatalf("applied group result: pending=%t results=%+v group=%+v", screen.Pending, screen.Results, screen.Group)
				}
				if tc.err == nil && len(screen.Results.Books) != 0 {
					t.Fatalf("empty group has books %+v", screen.Results.Books)
				}

				screen.Move(1)
				if entry, ok := screen.SelectedBook(); ok {
					t.Fatalf("empty/error group selected book %v", entry.ID)
				}
				if err := terminalForTest(&r).openLibraryResult(nil); err != nil {
					t.Fatal(err)
				}
				if screen.Group == nil || screen.Group.Name != names[1] ||
					!errors.Is(screen.Results.Err, tc.err) || r.libraryScreen != screen ||
					r.bookPath != "previous.fb2" || !r.Loaded || !r.opener.Active {
					t.Fatalf("opening empty/error group changed state: group=%+v results=%+v screen=%+v path=%q loaded=%t dialog=%+v",
						screen.Group, screen.Results, r.libraryScreen, r.bookPath, r.Loaded, r.opener)
				}
				if got := log.list(); !slices.Equal(got, []string{tc.lookup + ":" + names[1]}) {
					t.Fatalf("opening empty/error group made calls %q, want only initial lookup", got)
				}

				if err := terminalForTest(&r).escapeLibraryScreen(nil); err != nil {
					t.Fatal(err)
				}
				if screen.Group != nil || screen.Pending || screen.OpenErr != nil ||
					screen.Mode != tc.mode || screen.Query != query ||
					screen.Selection != parentSelection || screen.Results.Err != nil ||
					!slices.Equal(screen.Results.Names, names) || len(screen.Results.Books) != 0 {
					t.Fatalf("Esc from empty/error group left group=%+v pending=%t openErr=%v mode=%v query=%q selection=%+v results=%+v",
						screen.Group, screen.Pending, screen.OpenErr, screen.Mode, screen.Query, screen.Selection, screen.Results)
				}
				if r.libraryScreen != screen {
					t.Fatal("Esc from empty/error group closed the whole library screen")
				}
				if got := log.list(); !slices.Equal(got, []string{tc.lookup + ":" + names[1]}) {
					t.Fatalf("Esc from empty/error group made calls %q", got)
				}
			})
		}
	})
}

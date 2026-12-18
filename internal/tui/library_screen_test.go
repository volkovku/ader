package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"ader/internal/book"
	"ader/internal/history"
	"ader/internal/library"

	"github.com/jroimartin/gocui"
)

type libraryScreenSourceStub struct {
	all    func(context.Context, string) ([]library.Entry, error)
	author func(context.Context, string) ([]string, error)
	series func(context.Context, string) ([]string, error)
	title  func(context.Context, string) ([]library.Entry, error)
	open   func(context.Context, library.EntryID) (*book.Book, string, error)
}

func (s libraryScreenSourceStub) Search(ctx context.Context, query string) ([]library.Entry, error) {
	return s.all(ctx, query)
}

func (s libraryScreenSourceStub) SearchAuthors(ctx context.Context, query string) ([]string, error) {
	return s.author(ctx, query)
}

func (s libraryScreenSourceStub) SearchSeries(ctx context.Context, query string) ([]string, error) {
	return s.series(ctx, query)
}

func (s libraryScreenSourceStub) SearchTitles(ctx context.Context, query string) ([]library.Entry, error) {
	return s.title(ctx, query)
}

func (s libraryScreenSourceStub) OpenWithPath(ctx context.Context, id library.EntryID) (*book.Book, string, error) {
	return s.open(ctx, id)
}

func TestTC04_LibraryScreenSearchModes(t *testing.T) {
	const query = "  Ветер "
	general := []library.Entry{{ID: library.EntryID{Key: "b.fb2"}}, {ID: library.EntryID{Key: "a.fb2"}}}
	titles := []library.Entry{{ID: library.EntryID{Key: "a.fb2"}}}
	authors, series := []string{"Lem"}, []string{"Terra"}
	var calls []string
	source := libraryScreenSourceStub{
		all: func(_ context.Context, q string) ([]library.Entry, error) {
			calls = append(calls, "all:"+q)
			return general, nil
		},
		author: func(_ context.Context, q string) ([]string, error) {
			calls = append(calls, "authors:"+q)
			return authors, nil
		},
		series: func(_ context.Context, q string) ([]string, error) {
			calls = append(calls, "series:"+q)
			return series, nil
		},
		title: func(_ context.Context, q string) ([]library.Entry, error) {
			calls = append(calls, "titles:"+q)
			return titles, nil
		},
	}

	screen := libraryScreen{source: source, query: query}
	for _, tc := range []struct {
		step    int
		mode    librarySearchMode
		section string
		method  string
		result  librarySearchResult
	}{
		{0, librarySearchAll, "Книги", "all", librarySearchResult{books: general}},
		{1, librarySearchAuthors, "Авторы", "authors", librarySearchResult{names: authors}},
		{1, librarySearchSeries, "Серии", "series", librarySearchResult{names: series}},
		{1, librarySearchTitles, "Книги", "titles", librarySearchResult{books: titles}},
		{1, librarySearchAll, "Книги", "all", librarySearchResult{books: general}},
		{-1, librarySearchTitles, "Книги", "titles", librarySearchResult{books: titles}},
		{-1, librarySearchSeries, "Серии", "series", librarySearchResult{names: series}},
		{-1, librarySearchAuthors, "Авторы", "authors", librarySearchResult{names: authors}},
		{-1, librarySearchAll, "Книги", "all", librarySearchResult{books: general}},
	} {
		if tc.step != 0 {
			screen.switchMode(tc.step)
		}
		if screen.query != query || screen.mode != tc.mode || screen.mode.sectionTitle() != tc.section {
			t.Fatalf("switch by %d left mode %v, section %q, query %q, want %v, %q, %q",
				tc.step, screen.mode, screen.mode.sectionTitle(), screen.query, tc.mode, tc.section, query)
		}
		calls = nil
		got := searchLibrary(context.Background(), screen.source, screen.mode, screen.query)
		if !reflect.DeepEqual(got, tc.result) || !slices.Equal(calls, []string{tc.method + ":" + query}) {
			t.Errorf("mode %v returned %+v from calls %q, want %+v from %s", tc.mode, got, calls, tc.result, tc.method)
		}
	}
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
	screen := libraryScreen{
		query: "С",
		results: librarySearchResult{
			books: []library.Entry{oldBook},
			err:   searchErr,
		},
		selection: openList{selected: 3, top: 2},
		source: libraryScreenSourceStub{
			all: func(ctx context.Context, query string) ([]library.Entry, error) {
				started <- request{ctx: ctx, query: query}
				select {
				case <-ctx.Done():
				case <-release:
				}
				// Return a result even when canceled so the screen must discard it.
				return []library.Entry{oldBook}, nil
			},
			author: func(_ context.Context, query string) ([]string, error) {
				authorCalls <- query
				return []string{query}, nil
			},
		},
	}
	defer screen.cancelSearch()

	// Seed a pending timer far in the future so replacing it requires no wall-clock race.
	pendingTimer := time.AfterFunc(time.Hour, func() {})
	defer pendingTimer.Stop()
	screen.timer = pendingTimer
	for _, ch := range "е́" {
		if !screen.edit(0, ch) {
			t.Fatalf("editor rejected %q", ch)
		}
	}
	screen.scheduleSearch(func(apply func()) { allCallbacks <- apply })
	if pendingTimer.Stop() {
		t.Error("rapid edits left the prior debounce timer armed")
	}
	if !screen.pending || screen.selection != (openList{}) ||
		!reflect.DeepEqual(screen.results, librarySearchResult{}) {
		t.Fatalf("query edit left pending=%t, selection=%+v, results=%+v", screen.pending, screen.selection, screen.results)
	}
	first := receiveLibraryScreenEvent(t, started)
	if first.query != "Се́" {
		t.Fatalf("dispatched query = %q, want latest text %q", first.query, "Се́")
	}

	screen.switchMode(1)
	if !errors.Is(first.ctx.Err(), context.Canceled) {
		t.Fatal("changing mode did not cancel the running search")
	}
	scheduleAuthor := func() {
		screen.scheduleSearch(func(apply func()) { authorCallbacks <- apply })
	}
	scheduleAuthor()
	if got := receiveLibraryScreenEvent(t, authorCalls); got != first.query {
		t.Errorf("changed mode dispatched %q, want preserved query %q", got, first.query)
	}
	stale := receiveLibraryScreenEvent(t, authorCallbacks)
	if !screen.pending || len(screen.results.names) != 0 {
		t.Fatal("worker applied author results before the queue callback")
	}
	select {
	case <-allCallbacks:
		t.Fatal("canceled book search enqueued its results")
	default:
	}

	if !screen.edit(gocui.KeyBackspace2, 0) || screen.query != "Се" {
		t.Fatalf("backspace left query %q, want Се", screen.query)
	}
	scheduleAuthor()
	stale()
	if !screen.pending || len(screen.results.names) != 0 {
		t.Fatal("outdated queue callback changed current search state")
	}
	if got := receiveLibraryScreenEvent(t, authorCalls); got != "Се" {
		t.Errorf("replacement search dispatched %q, want Се", got)
	}
	receiveLibraryScreenEvent(t, authorCallbacks)()
	if screen.pending || !slices.Equal(screen.results.names, []string{"Се"}) {
		t.Fatalf("applying latest callback left pending=%t, results=%+v", screen.pending, screen.results)
	}

	scheduleAuthor()
	receiveLibraryScreenEvent(t, authorCalls)
	canceled := receiveLibraryScreenEvent(t, authorCallbacks)
	screen.cancelSearch()
	canceled()
	if screen.pending || !reflect.DeepEqual(screen.results, librarySearchResult{}) {
		t.Fatal("explicitly canceled callback changed search state")
	}

	for range "Се" {
		screen.edit(gocui.KeyBackspace, 0)
	}
	screen.edit(gocui.KeySpace, 0)
	scheduleAuthor()
	if screen.query != " " || screen.pending || screen.timer != nil || screen.cancel != nil ||
		!reflect.DeepEqual(screen.results, librarySearchResult{}) {
		t.Fatalf("blank input left query=%q, pending=%t, timer=%v, results=%+v",
			screen.query, screen.pending, screen.timer, screen.results)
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
	screen := libraryScreen{results: librarySearchResult{books: entries}}
	for _, tc := range []struct {
		step  int
		index int
	}{{-5, 0}, {1, 1}, {5, 1}, {-1, 0}} {
		screen.move(tc.step)
		if entry, ok := screen.selectedBook(); !ok || entry.ID != entries[tc.index].ID {
			t.Errorf("moving by %d selected %v (%t), want %v", tc.step, entry.ID, ok, entries[tc.index].ID)
		}
	}
	for i, want := range []string{"untitled.fb2", "Книга два · A B, C"} {
		if got := libraryResultLabel(entries[i]); got != want {
			t.Errorf("label for %q = %q, want %q", entries[i].ID.Key, got, want)
		}
	}

	screen.switchMode(-1)
	screen.results.books = entries
	if entry, ok := screen.selectedBook(); !ok || entry.ID != entries[0].ID {
		t.Errorf("title search selected %v (%t), want %v", entry.ID, ok, entries[0].ID)
	}
	for _, tc := range []struct {
		name      string
		mode      librarySearchMode
		result    librarySearchResult
		pending   bool
		selection int
	}{
		{name: "authors", mode: librarySearchAuthors, result: librarySearchResult{books: entries, names: []string{"Author"}}},
		{name: "series", mode: librarySearchSeries, result: librarySearchResult{books: entries, names: []string{"Series"}}},
		{name: "error", result: librarySearchResult{books: entries, err: errors.New("search failed")}},
		{name: "pending", result: librarySearchResult{books: entries}, pending: true},
		{name: "empty"},
		{name: "missing", result: librarySearchResult{books: entries}, selection: len(entries)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			screen.switchMode(int(tc.mode - screen.mode))
			screen.results, screen.pending, screen.selection.selected = tc.result, tc.pending, tc.selection
			if entry, ok := screen.selectedBook(); ok {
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
	position := openList{selected: 1, top: 1}
	previousPath := filepath.Join(root, "current.txt")
	r := reader{
		bookPath: previousPath,
		loaded:   true,
		opener:   bookDialog{active: true, tab: librariesTab, libraries: libraries, librariesList: position},
	}
	if err := r.selectBook(nil); err != nil {
		t.Fatal(err)
	}
	first := r.libraryScreen
	if first == nil || first.entry != selected || first.mode != librarySearchAll ||
		first.query != "" || first.pending || !reflect.DeepEqual(first.results, librarySearchResult{}) {
		t.Fatalf("new screen = %+v, want the selected library with empty all-mode search", first)
	}
	if dir, ok := first.source.(*library.Directory); !ok || dir.Status() != (library.IndexStatus{}) {
		t.Fatalf("opening screen initialized its snapshot or used unexpected source %T", first.source)
	}

	shortcut := r.readerKey('o', func(*gocui.Gui, *gocui.View) error {
		t.Fatal("reader shortcut ran with library screen active")
		return nil
	})
	for _, handler := range []func(*gocui.Gui, *gocui.View) error{shortcut, r.toggleHelp, r.toggleNarrationPause} {
		if err := handler(nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	first.edit(0, '界')
	first.switchMode(1)
	if first.query != "o? 界" || first.mode != librarySearchAuthors || r.helpOpen {
		t.Fatalf("editing and switching left query %q, mode %v, help open %t", first.query, first.mode, r.helpOpen)
	}

	g := &gocui.Gui{}
	for _, name := range []string{"status", openView} {
		if _, err := g.SetView(name, 0, 0, 8, 3); err != gocui.ErrUnknownView {
			t.Fatal(err)
		}
	}
	x, y, width, height, ok := libraryScreenRect(80, 24)
	if !ok || x != 10 || y != 3 || width != 60 || height != 18 {
		t.Fatalf("modal rectangle = (%d, %d, %d, %d, %t), want (10, 3, 60, 18, true)", x, y, width, height, ok)
	}
	theme := r.activeTheme()
	if err := r.drawLibrarySearchPane(g, theme, first, x, y, width); err != nil {
		t.Fatal(err)
	}
	if err := drawLibraryResultsPane(g, theme, first, x, y+3, width, height-3); err != nil {
		t.Fatal(err)
	}
	searchFrame, err := g.View(librarySearchView + "-frame")
	if err != nil {
		t.Fatal(err)
	}
	if top := libraryFormRow(searchFrame, 0); !strings.HasPrefix(top, "╭[Общий] [Авторы] [Серии] [Название]") ||
		!strings.HasSuffix(top, "[Домашняя 漢 界 ]╮") || len([]rune(top)) != width {
		t.Errorf("search frame border = %q, want four tabs and right-aligned full-width registry label in %d buffer cells", top, width)
	}
	resultsFrame, err := g.View(libraryResultsView + "-frame")
	if err != nil {
		t.Fatal(err)
	}
	if top := libraryFormRow(resultsFrame, 0); !strings.HasPrefix(top, "╭[Авторы]") {
		t.Errorf("results frame border = %q, want author section title", top)
	}
	input, err := g.SetCurrentView(librarySearchView)
	if err != nil {
		t.Fatal(err)
	}
	g.Cursor = true
	if row := strings.TrimRight(libraryFormRow(input, 0), " "); row != " Поиск: o? 界" {
		t.Errorf("search input row = %q, want query field", row)
	}
	if cx, cy := input.Cursor(); cx != 13 || cy != 0 {
		t.Errorf("search cursor = (%d, %d), want (13, 0)", cx, cy)
	}
	if err := r.closeLibraryScreen(g); err != nil {
		t.Fatal(err)
	}
	if r.libraryScreen != nil || g.Cursor || g.CurrentView() == nil || g.CurrentView().Name() != openView ||
		!r.opener.active || r.opener.tab != librariesTab || r.opener.librariesList != position {
		t.Fatalf("closing search left screen=%+v, cursor=%t, focus=%v and dialog=%+v",
			r.libraryScreen, g.Cursor, g.CurrentView(), r.opener)
	}
	for _, name := range []string{librarySearchView, librarySearchView + "-frame", libraryResultsView, libraryResultsView + "-frame"} {
		if _, err := g.View(name); err != gocui.ErrUnknownView {
			t.Errorf("closing search left %q: %v", name, err)
		}
	}

	if err := r.selectBook(nil); err != nil {
		t.Fatal(err)
	}
	reopened := r.libraryScreen
	if reopened == nil || reopened == first || reopened.entry != selected || reopened.mode != librarySearchAll || reopened.query != "" {
		t.Fatalf("reopened search = %+v, want fresh state for %v", reopened, selected)
	}
	defer reopened.cancelSearch()
	for _, ch := range "Ветер" {
		reopened.edit(0, ch)
	}
	callbacks := make(chan func(), 1)
	reopened.scheduleSearch(func(apply func()) { callbacks <- apply })
	receiveLibraryScreenEvent(t, callbacks)()
	if entry, ok := reopened.selectedBook(); !ok || entry.ID.Key != "nested/a-book.fb2" {
		t.Fatalf("selected book = %v (%t), want first fixture", entry.ID, ok)
	}
	if err := os.Remove(unavailable); err != nil {
		t.Fatal(err)
	}
	if err := r.openLibraryResult(g); err != nil {
		t.Fatal(err)
	}
	if r.libraryScreen != reopened || reopened.selection != (openList{}) ||
		len(reopened.results.books) != 2 || !r.loaded || r.bookPath != previousPath {
		t.Fatalf("failed open left screen=%+v, reader loaded=%t and path=%q", r.libraryScreen, r.loaded, r.bookPath)
	}
	if err := drawLibraryResultsPane(g, theme, reopened, x, y+3, width, height-3); err != nil {
		t.Fatal(err)
	}
	results, err := g.View(libraryResultsView)
	if err != nil {
		t.Fatal(err)
	}
	if first, second, message := libraryFormRow(results, 0), libraryFormRow(results, 1), libraryFormRow(results, 2); !strings.Contains(first, "Ветер") || !strings.Contains(second, "Ветер") || strings.TrimSpace(message) == "" {
		t.Errorf("failed open displayed rows %q, %q, %q, want both books followed by the error", first, second, message)
	}
	reopened.move(1)
	if entry, ok := reopened.selectedBook(); !ok || entry.ID.Key != "nested/book.fb2" {
		t.Fatalf("selected book = %v (%t), want nested fixture", entry.ID, ok)
	}
	if err := r.openLibraryResult(g); err != nil {
		t.Fatal(err)
	}
	if r.session != nil {
		defer r.session.Close()
	}
	if r.libraryScreen != nil || r.opener.active || !r.loaded || r.bookPath != path ||
		len(r.sourceLines) == 0 || !slices.Equal(r.opener.libraries, libraries) ||
		g.CurrentView() == nil || g.CurrentView().Name() != "status" {
		t.Fatalf("opening result left path=%q, loaded=%t, lines=%d, screen=%+v, dialog=%+v, focus=%v",
			r.bookPath, r.loaded, len(r.sourceLines), r.libraryScreen, r.opener, g.CurrentView())
	}
	recents, err := history.Recents()
	if err != nil || len(recents) != 1 || recents[0].Path != path || recents[0].Title != "Ветер" {
		t.Fatalf("reading history = %+v, %v, want opened fixture path %q and title Ветер", recents, err, path)
	}
}

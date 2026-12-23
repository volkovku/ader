package tui

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"ader/internal/book"
	"ader/internal/library"

	"github.com/jroimartin/gocui"
)

func libraryLoadingSource(log *libraryScreenCallLog, books []library.Entry) libraryScreenSourceStub {
	nameSearch := func(label string) func(context.Context, string) ([]string, error) {
		return func(_ context.Context, query string) ([]string, error) {
			log.add(label + ":" + query)
			return []string{query}, nil
		}
	}
	findBooks := func(_ context.Context, text string, scope library.BookScope, order library.BookOrder) ([]library.Entry, int, error) {
		switch scope {
		case library.BookScopeAll:
			log.add("all:" + text)
		case library.BookScopeTitle:
			log.add("titles:" + text)
		case library.BookScopeAuthor:
			log.add("author:" + text)
		case library.BookScopeSeries:
			log.add("series:" + text)
		default:
			log.add(fmt.Sprintf("unknown-scope-%d:%s", scope, text))
		}
		return books, len(books), nil
	}
	return libraryScreenSourceStub{
		findBooks: findBooks,
		author:    nameSearch("authors"),
		series:    nameSearch("series"),
		open: func(context.Context, library.EntryID) (*book.Book, book.Location, error) {
			log.add("open")
			return nil, book.Location{}, errors.New("unexpected OpenWithLocation")
		},
	}
}

func newBlockedLibraryIndex(t *testing.T, result error) (func(context.Context, func(library.IndexProgress)) error, <-chan context.Context, func(), <-chan struct{}) {
	t.Helper()
	release := make(chan struct{})
	var once sync.Once
	releaseNow := func() {
		once.Do(func() { close(release) })
	}
	t.Cleanup(releaseNow)
	started := make(chan context.Context, 4)
	done := make(chan struct{})
	reindex := func(ctx context.Context, _ func(library.IndexProgress)) error {
		defer close(done)
		started <- ctx
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-release:
			if err := ctx.Err(); err != nil {
				return err
			}
			return result
		}
	}
	return reindex, started, releaseNow, done
}

func libraryLoadingTheme() Theme {
	r := AppPresenter{}
	return r.activeTheme()
}

func libraryLoadingCallbacks(buffer int) (func(func()), <-chan func()) {
	callbacks := make(chan func(), buffer)
	return func(apply func()) { callbacks <- apply }, callbacks
}

func assertNoLibraryCallback(t *testing.T, callbacks <-chan func(), label string) {
	t.Helper()
	select {
	case <-callbacks:
		t.Fatalf("%s: unexpected callback enqueued", label)
	default:
	}
}

func drawLibraryResultsLines(t *testing.T, g *gocui.Gui, theme Theme, screen *LibrarySearchPresenter, columns, rows int) []string {
	t.Helper()
	x, y := 2, 2
	if err := DrawLibraryResultsPane(g, theme, screen, x, y, columns+2, rows+2); err != nil {
		t.Fatalf("draw results pane interior %dx%d: %v", columns, rows, err)
	}
	view, err := g.View(LibraryResultsView)
	if err != nil {
		t.Fatalf("results view after draw: %v", err)
	}
	return view.BufferLines()
}

func assertLibraryLoadingFrame(t *testing.T, g *gocui.Gui, theme Theme, screen *LibrarySearchPresenter, columns, rows int, glyph rune, label string) {
	t.Helper()
	lines := drawLibraryResultsLines(t, g, theme, screen, columns, rows)
	wantLine := string(glyph) + " Loading"
	wantColumn := (columns - len(wantLine)) / 2
	wantRow := (rows - 1) / 2
	for row, line := range lines {
		if row == wantRow {
			want := strings.Repeat(" ", wantColumn) + wantLine
			if got := strings.TrimRight(line, " "); got != want {
				t.Errorf("%s: interior %dx%d row %d = %q, want %q at column %d",
					label, columns, rows, row, got, want, wantColumn)
			}
			continue
		}
		if strings.TrimSpace(line) != "" {
			t.Errorf("%s: interior %dx%d unexpected nonblank row %d = %q, want only the spinner at row %d",
				label, columns, rows, row, line, wantRow)
		}
	}
	if len(lines) <= wantRow {
		t.Errorf("%s: interior %dx%d rendered %d rows, want spinner at row %d",
			label, columns, rows, len(lines), wantRow)
	}
	for row := rows; row < len(lines); row++ {
		if strings.TrimSpace(lines[row]) != "" {
			t.Errorf("%s: interior %dx%d nonblank row %d beyond interior: %q",
				label, columns, rows, row, lines[row])
		}
	}
}

func assertBlankLibraryResultsPane(t *testing.T, g *gocui.Gui, theme Theme, screen *LibrarySearchPresenter, columns, rows int, label string) {
	t.Helper()
	for row, line := range drawLibraryResultsLines(t, g, theme, screen, columns, rows) {
		if strings.TrimSpace(line) != "" {
			t.Errorf("%s: row %d = %q, want blank results pane", label, row, line)
		}
	}
}

func TestTC01_LibraryLoadingSpinnerCentersAndAdvances(t *testing.T) {
	log := &libraryScreenCallLog{}
	screen := &LibrarySearchPresenter{Source: libraryLoadingSource(log, nil)}
	reindex, started, _, _ := newBlockedLibraryIndex(t, nil)
	enqueue, enqueued := libraryLoadingCallbacks(32)
	screen.StartIndex(reindex, enqueue)
	t.Cleanup(screen.CancelIndex)

	if screen.Loading == nil {
		t.Fatal("startIndex did not mark the screen loading")
	}
	if screen.Loading.Frame != 0 {
		t.Fatalf("initial loading frame = %d, want 0", screen.Loading.Frame)
	}
	if screen.Query != "" || screen.Mode != LibrarySearchAll || screen.Pending ||
		screen.IndexErr != nil || !reflect.DeepEqual(screen.Results, LibrarySearchResult{}) {
		t.Fatalf("startIndex changed screen state: query=%q mode=%v pending=%t indexErr=%v results=%+v",
			screen.Query, screen.Mode, screen.Pending, screen.IndexErr, screen.Results)
	}
	ctx := receiveLibraryScreenEvent(t, started)
	if ctx == nil || ctx.Err() != nil {
		t.Fatalf("index operation context before input = %v", ctx.Err())
	}
	if got := log.list(); len(got) != 0 {
		t.Fatalf("indexing started search calls %q", got)
	}

	r := AppPresenter{}
	theme := r.activeTheme()
	g := newLibraryScreenGUI(t)
	interiors := []struct {
		name          string
		columns, rows int
	}{
		{"minimum", 10, 2},
		{"odd columns and odd rows", 11, 3},
		{"even columns and even rows", 12, 4},
		{"odd columns and even rows", 15, 4},
		{"even columns and odd rows", 14, 5},
	}
	for _, interior := range interiors {
		assertLibraryLoadingFrame(t, g, theme, screen, interior.columns, interior.rows, '|', "initial "+interior.name)
	}

	if err := terminalForTest(&r).drawLibrarySearchPane(g, theme, screen, 2, 2, 60); err != nil {
		t.Fatal(err)
	}
	input, err := g.View(LibrarySearchPane)
	if err != nil {
		t.Fatal(err)
	}
	if row := strings.TrimRight(libraryFormRow(input, 0), " "); row != " Search:" {
		t.Errorf("search input row while loading = %q, want %q", row, " Search:")
	}
	if x, y := input.Cursor(); x != 9 || y != 0 {
		t.Errorf("search cursor while loading = (%d, %d), want (9, 0)", x, y)
	}
	searchFrame, err := g.View(LibrarySearchPane + "-frame")
	if err != nil {
		t.Fatal(err)
	}
	searchBorder := libraryFormRow(searchFrame, 0)
	for _, label := range []string{"[All]", "[Authors]", "[Series]", "[Title]"} {
		if !strings.Contains(searchBorder, label) {
			t.Errorf("search border while loading = %q, missing tab %q", searchBorder, label)
		}
	}
	gResults := newLibraryScreenGUI(t)
	assertLibraryLoadingFrame(t, gResults, theme, screen, 20, 5, '|', "results frame while loading")
	resultsFrame, err := gResults.View(LibraryResultsView + "-frame")
	if err != nil {
		t.Fatal(err)
	}
	if top := libraryFormRow(resultsFrame, 0); !strings.HasPrefix(top, "╭[Books]") {
		t.Errorf("results frame border while loading = %q, want section title prefix", top)
	}

	screen.Move(1)
	screen.Move(-1)
	if entry, ok := screen.SelectedBook(); ok {
		t.Errorf("loading screen selected book %v", entry.ID)
	}
	enterReader := AppPresenter{libraryScreen: screen}
	if err := terminalForTest(&enterReader).openLibraryResult(gResults); err != nil {
		t.Fatal(err)
	}
	if enterReader.libraryScreen != screen || len(log.list()) != 0 {
		t.Fatalf("Enter while loading closed screen or called source %q", log.list())
	}

	frames := []rune{'|', '/', '-', '\\'}
	for step := 1; step <= len(frames); step++ {
		oldGlyph, wantGlyph := frames[step-1], '|'
		if step < len(frames) {
			wantGlyph = frames[step]
		}
		apply := receiveLibraryScreenEvent(t, enqueued)
		if apply == nil {
			t.Fatalf("step %d: nil frame callback", step)
		}
		assertLibraryLoadingFrame(t, g, theme, screen, 12, 4, oldGlyph, "before applying next frame")
		apply()
		if screen.Loading == nil {
			t.Fatalf("step %d: applying frame cleared loading", step)
		}
		if wantFrame := step % len(frames); screen.Loading.Frame != wantFrame {
			t.Errorf("step %d: loading frame = %d, want %d", step, screen.Loading.Frame, wantFrame)
		}
		interior := interiors[step%len(interiors)]
		assertLibraryLoadingFrame(t, g, theme, screen, interior.columns, interior.rows, wantGlyph,
			"step "+interior.name)
	}

	withheld := receiveLibraryScreenEvent(t, enqueued)
	if withheld == nil {
		t.Fatal("expected a queued frame callback after wrapping")
	}
	if screen.Loading == nil || screen.Loading.Frame != 0 {
		t.Fatalf("wrapped loading state = %+v, want frame 0", screen.Loading)
	}
	assertLibraryLoadingFrame(t, g, theme, screen, 15, 4, '|', "after frame wrap")
	// Hold the queued tick and verify no successor is armed until it applies.
	time.Sleep(400 * time.Millisecond)
	assertNoLibraryCallback(t, enqueued, "successor while frame withheld")
	if screen.Loading == nil || screen.Loading.Frame != 0 {
		t.Fatalf("withheld frame changed loading state = %+v, want frame 0", screen.Loading)
	}
	assertLibraryLoadingFrame(t, g, theme, screen, 15, 4, '|', "while frame withheld")

	withheld()
	if screen.Loading == nil || screen.Loading.Frame != 1 {
		t.Fatalf("applying withheld frame left loading = %+v, want frame 1", screen.Loading)
	}
	assertLibraryLoadingFrame(t, g, theme, screen, 15, 4, '/', "after applying withheld frame")
	next := receiveLibraryScreenEvent(t, enqueued)
	if next == nil {
		t.Fatal("applying withheld frame did not resume the animation")
	}
	next()
	if screen.Loading == nil || screen.Loading.Frame != 2 {
		t.Fatalf("successor frame left loading = %+v, want frame 2", screen.Loading)
	}
	assertLibraryLoadingFrame(t, g, theme, screen, 15, 4, '-', "after resuming animation")
	if got := log.list(); len(got) != 0 {
		t.Fatalf("loading started search calls %q", got)
	}
}

func TestTC02_LibraryLoadingCoalescesEditsUntilIndexSuccess(t *testing.T) {
	log := &libraryScreenCallLog{}
	found := []library.Entry{{
		ID:       library.EntryID{Source: "stub", Key: "found.fb2"},
		Metadata: book.Metadata{Title: "Найденная книга"},
	}}
	source := libraryLoadingSource(log, found)
	source.status = func() library.IndexStatus {
		return library.IndexStatus{SkippedINPXFiles: 1, SkippedINPXRows: 2}
	}
	screen := &LibrarySearchPresenter{Source: source, Order: LibraryDefaultOrder}
	reindex, started, release, _ := newBlockedLibraryIndex(t, nil)
	enqueue, enqueued := libraryLoadingCallbacks(32)
	screen.StartIndex(reindex, enqueue)
	t.Cleanup(screen.CancelIndex)
	loading := screen.Loading
	if loading == nil {
		t.Fatal("startIndex did not mark the screen loading")
	}
	ctx := receiveLibraryScreenEvent(t, started)
	if ctx == nil || ctx.Err() != nil {
		t.Fatalf("index operation context before input = %v", ctx.Err())
	}
	oldTick := receiveLibraryScreenEvent(t, enqueued)
	if oldTick == nil {
		t.Fatal("expected a captured frame callback while loading")
	}

	edits := []struct {
		key gocui.Key
		ch  rune
	}{
		{ch: 'В'}, {ch: 'е'}, {ch: 'т'}, {ch: 'е'}, {ch: 'р'},
		{key: gocui.KeyBackspace},
		{key: gocui.KeySpace},
		{ch: 'р'},
		{key: gocui.KeyBackspace2},
		{key: gocui.KeyBackspace2},
		{ch: 'р'},
	}
	for _, edit := range edits {
		if !screen.Edit(edit.key, edit.ch) {
			t.Fatalf("editor rejected (%v, %q)", edit.key, edit.ch)
		}
		screen.ScheduleSearch(enqueue)
	}
	for _, step := range []int{1, 1, -1, 1, 1} {
		screen.SwitchMode(step)
		screen.ScheduleSearch(enqueue)
	}
	if screen.Query != "Ветер" || screen.Mode != LibrarySearchTitles {
		t.Fatalf("edited loaded screen = query %q mode %v, want %q and %v",
			screen.Query, screen.Mode, "Ветер", LibrarySearchTitles)
	}
	if screen.Loading != loading || loading.Frame != 0 || ctx.Err() != nil {
		t.Fatalf("edits changed loading=%v frame=%d ctxErr=%v",
			screen.Loading != loading, loading.Frame, ctx.Err())
	}
	if screen.Pending || screen.Timer != nil || screen.Cancel != nil ||
		!reflect.DeepEqual(screen.Results, LibrarySearchResult{}) {
		t.Fatalf("edits while loading left pending=%t timer=%v cancel=%v results=%+v",
			screen.Pending, screen.Timer, screen.Cancel, screen.Results)
	}
	if got := log.list(); len(got) != 0 {
		t.Fatalf("edits or mode changes while loading searched %q", got)
	}
	assertNoLibraryCallback(t, enqueued, "edits and mode changes while loading")

	r := AppPresenter{}
	theme := r.activeTheme()
	g := newLibraryScreenGUI(t)
	if err := terminalForTest(&r).drawLibrarySearchPane(g, theme, screen, 2, 2, 60); err != nil {
		t.Fatal(err)
	}
	input, err := g.View(LibrarySearchPane)
	if err != nil {
		t.Fatal(err)
	}
	if row := strings.TrimRight(libraryFormRow(input, 0), " "); row != " Search: Ветер" {
		t.Errorf("search input row while loading = %q, want %q", row, " Search: Ветер")
	}
	if x, y := input.Cursor(); x != 14 || y != 0 {
		t.Errorf("search cursor after edits while loading = (%d, %d), want (14, 0)", x, y)
	}
	searchFrame, err := g.View(LibrarySearchPane + "-frame")
	if err != nil {
		t.Fatal(err)
	}
	if top := libraryFormRow(searchFrame, 0); !strings.Contains(top, "[Title]") {
		t.Errorf("search border after mode edits = %q, missing active section label", top)
	}
	assertLibraryLoadingFrame(t, g, theme, screen, 30, 6, '|', "edited screen while loading")

	release()
	completion := receiveLibraryScreenEvent(t, enqueued)
	if completion == nil {
		t.Fatal("nil index completion callback")
	}
	completion()
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatalf("completion left index context err = %v, want context.Canceled", ctx.Err())
	}
	if screen.Loading != nil || screen.IndexErr != nil {
		t.Fatalf("completion left loading=%+v indexErr=%v", screen.Loading, screen.IndexErr)
	}
	if !screen.Pending || screen.Timer == nil || screen.Cancel == nil ||
		!reflect.DeepEqual(screen.Results, LibrarySearchResult{}) {
		t.Fatalf("completion search state: pending=%t timer=%v cancel=%v results=%+v",
			screen.Pending, screen.Timer, screen.Cancel, screen.Results)
	}
	if got := log.list(); len(got) != 0 {
		t.Fatalf("search ran immediately on completion instead of debouncing: %q", got)
	}
	pendingText := strings.Join(drawLibraryResultsLines(t, g, theme, screen, 40, 6), "\n")
	if !strings.Contains(pendingText, "Searching…") {
		t.Errorf("pending results pane = %q, want Searching…", pendingText)
	}
	if strings.Contains(pendingText, "Loading") {
		t.Errorf("pending results pane still shows loading: %q", pendingText)
	}

	searchApply := receiveLibraryScreenEvent(t, enqueued)
	if searchApply == nil {
		t.Fatal("nil search result callback")
	}
	searchApply()
	if screen.Pending || screen.Timer != nil || screen.Cancel != nil ||
		screen.Results.Err != nil || !reflect.DeepEqual(screen.Results.Books, found) {
		t.Fatalf("search completion: pending=%t timer=%v cancel=%v results=%+v",
			screen.Pending, screen.Timer, screen.Cancel, screen.Results)
	}
	if got := log.list(); len(got) != 1 || got[0] != "titles:Ветер" {
		t.Fatalf("search calls after index success = %q, want [titles:Ветер]", got)
	}
	resultText := strings.Join(drawLibraryResultsLines(t, g, theme, screen, 50, 6), "\n")
	if !strings.Contains(resultText, "Найденная книга") {
		t.Errorf("result pane = %q, want resulting book", resultText)
	}
	resultsFrame, err := g.View(LibraryResultsView + "-frame")
	if err != nil {
		t.Fatal(err)
	}
	if top := libraryFormRow(resultsFrame, 0); !strings.Contains(top, "[!] [Books] 1 INPX: 1 files, 2 rows skipped") {
		t.Errorf("results frame after successful search = %q, want counted English INPX warning", top)
	}

	oldTick()
	if loading.Frame != 0 || screen.Loading != nil || screen.Pending || screen.Timer != nil {
		t.Fatalf("stale frame callback changed completed screen: loadingFrame=%d loading=%+v pending=%t timer=%v",
			loading.Frame, screen.Loading, screen.Pending, screen.Timer)
	}
	assertNoLibraryCallback(t, enqueued, "stale frame after index completion")
}

func TestLibraryLoadingBlankQueryShowsSearchGuide(t *testing.T) {
	queries := []struct {
		name  string
		query string
	}{
		{name: "empty", query: ""},
		{name: "whitespace-only", query: " \t "},
	}
	for _, tc := range queries {
		for _, bookCount := range []int{0, 1, 1234} {
			t.Run(fmt.Sprintf("%s/%d", tc.name, bookCount), func(t *testing.T) {
				log := &libraryScreenCallLog{}
				statusCalls := 0
				published := library.IndexStatus{Indexed: true, BookCount: bookCount}
				source := libraryLoadingSource(log, []library.Entry{{ID: library.EntryID{Source: "stub", Key: "book.fb2"}}})
				source.status = func() library.IndexStatus {
					statusCalls++
					return published
				}
				screen := &LibrarySearchPresenter{
					Source:      source,
					Query:       tc.query,
					IndexStatus: library.IndexStatus{Indexed: true, BookCount: 999},
				}
				reindex, started, release, done := newBlockedLibraryIndex(t, nil)
				enqueue, enqueued := libraryLoadingCallbacks(64)
				screen.StartIndex(reindex, enqueue)
				t.Cleanup(screen.CancelIndex)
				loading := screen.Loading
				if loading == nil {
					t.Fatal("startIndex did not mark the screen loading")
				}
				if screen.IndexStatus != (library.IndexStatus{}) {
					t.Errorf("startIndex did not reset saved index status: %+v", screen.IndexStatus)
				}
				ctx := receiveLibraryScreenEvent(t, started)
				if ctx == nil || ctx.Err() != nil {
					t.Fatalf("index operation context = %v", ctx.Err())
				}
				oldTick := receiveLibraryScreenEvent(t, enqueued)
				if oldTick == nil {
					t.Fatal("expected a captured frame callback")
				}
				if statusCalls != 0 {
					t.Errorf("source status queried before successful completion: %d calls", statusCalls)
				}

				release()
				completion := receiveLibraryScreenEvent(t, enqueued)
				if completion == nil {
					t.Fatal("nil index completion callback")
				}
				completion()
				select {
				case <-done:
				default:
					t.Fatal("released blocker did not finish")
				}
				if !errors.Is(ctx.Err(), context.Canceled) {
					t.Fatalf("success completion left index context err = %v, want context.Canceled", ctx.Err())
				}
				if screen.Loading != nil || screen.IndexErr != nil || screen.Pending ||
					screen.Timer != nil || screen.Cancel != nil ||
					!reflect.DeepEqual(screen.Results, LibrarySearchResult{}) {
					t.Fatalf("blank success left loading=%+v indexErr=%v pending=%t timer=%v cancel=%v results=%+v",
						screen.Loading, screen.IndexErr, screen.Pending, screen.Timer, screen.Cancel, screen.Results)
				}
				if statusCalls != 1 {
					t.Errorf("successful completion queried source status %d times, want 1", statusCalls)
				}
				if screen.IndexStatus != published {
					t.Errorf("saved index status = %+v, want %+v", screen.IndexStatus, published)
				}
				if got := log.list(); len(got) != 0 {
					t.Fatalf("blank success searched %q", got)
				}
				assertNoLibraryCallback(t, enqueued, "blank success")

				g := newLibraryScreenGUI(t)
				theme := libraryLoadingTheme()
				beforeDrawCalls := statusCalls
				lines := drawLibraryResultsLines(t, g, theme, screen, 60, 12)
				if statusCalls != beforeDrawCalls {
					t.Errorf("redraw queried source status %d -> %d", beforeDrawCalls, statusCalls)
				}
				if text := strings.Join(lines, "\n"); strings.Contains(text, "Loading") {
					t.Errorf("results pane still shows loading: %q", text)
				}
				assertLibraryGuideRows(t, tc.name, lines, 60, 12, bookCount)

				oldTick()
				if loading.Frame != 0 || screen.Loading != nil || screen.Pending || screen.Timer != nil ||
					screen.IndexStatus != published {
					t.Fatalf("stale frame callback after blank success: loadingFrame=%d loading=%+v pending=%t timer=%v status=%+v",
						loading.Frame, screen.Loading, screen.Pending, screen.Timer, screen.IndexStatus)
				}
				if statusCalls != beforeDrawCalls {
					t.Errorf("stale frame callback queried source status %d -> %d", beforeDrawCalls, statusCalls)
				}
				if got := log.list(); len(got) != 0 {
					t.Fatalf("stale callback searched %q", got)
				}
				if screen.Query != tc.query {
					t.Errorf("blank success changed query from %q to %q", tc.query, screen.Query)
				}
				assertNoLibraryCallback(t, enqueued, "stale frame after blank success")
				assertLibraryGuideRows(t, tc.name+" after stale tick",
					drawLibraryResultsLines(t, g, theme, screen, 60, 12), 60, 12, bookCount)
			})
		}
	}

	t.Run("failed completion does not publish guide", func(t *testing.T) {
		log := &libraryScreenCallLog{}
		statusCalls := 0
		source := libraryLoadingSource(log, nil)
		source.status = func() library.IndexStatus {
			statusCalls++
			return library.IndexStatus{Indexed: true, BookCount: 124}
		}
		indexErr := errors.New("index failed")
		screen := &LibrarySearchPresenter{
			Source:      source,
			IndexStatus: library.IndexStatus{Indexed: true, BookCount: 7},
		}
		reindex, started, release, done := newBlockedLibraryIndex(t, indexErr)
		enqueue, enqueued := libraryLoadingCallbacks(64)
		screen.StartIndex(reindex, enqueue)
		t.Cleanup(screen.CancelIndex)
		if screen.Loading == nil {
			t.Fatal("startIndex did not mark the screen loading")
		}
		ctx := receiveLibraryScreenEvent(t, started)
		if ctx == nil || ctx.Err() != nil {
			t.Fatalf("index operation context = %v", ctx.Err())
		}
		oldTick := receiveLibraryScreenEvent(t, enqueued)
		if oldTick == nil {
			t.Fatal("expected a captured frame callback")
		}
		release()
		completion := receiveLibraryScreenEvent(t, enqueued)
		if completion == nil {
			t.Fatal("nil index completion callback")
		}
		completion()
		select {
		case <-done:
		default:
			t.Fatal("released blocker did not finish")
		}
		if !errors.Is(ctx.Err(), context.Canceled) {
			t.Fatalf("error completion left index context err = %v, want context.Canceled", ctx.Err())
		}
		if !errors.Is(screen.IndexErr, indexErr) {
			t.Fatalf("screen.indexErr = %v, want %v", screen.IndexErr, indexErr)
		}
		if statusCalls != 0 {
			t.Errorf("failed completion queried source status %d times, want 0", statusCalls)
		}
		if screen.IndexStatus != (library.IndexStatus{}) {
			t.Errorf("failed completion saved index status %+v, want zero", screen.IndexStatus)
		}
		if screen.Loading != nil || screen.Pending || screen.Timer != nil || screen.Cancel != nil {
			t.Fatalf("error completion left loading=%+v pending=%t timer=%v cancel=%v",
				screen.Loading, screen.Pending, screen.Timer, screen.Cancel)
		}
		if got := log.list(); len(got) != 0 {
			t.Fatalf("index failure searched %q", got)
		}
		g := newLibraryScreenGUI(t)
		theme := libraryLoadingTheme()
		text := strings.Join(drawLibraryResultsLines(t, g, theme, screen, 60, 12), "\n")
		if !strings.Contains(text, indexErr.Error()) {
			t.Errorf("failed index pane = %q, want error text", text)
		}
		for _, absent := range []string{"124 books", libraryGuidePromptFull, libraryGuidePromptCompact} {
			if strings.Contains(text, absent) {
				t.Errorf("failed index pane = %q, must not contain guide text %q", text, absent)
			}
		}
		if statusCalls != 0 {
			t.Errorf("failed index redraw queried source status %d times, want 0", statusCalls)
		}
		oldTick()
		if screen.Loading != nil || screen.IndexStatus != (library.IndexStatus{}) || statusCalls != 0 {
			t.Fatalf("stale tick after failure: loading=%+v status=%+v statusCalls=%d",
				screen.Loading, screen.IndexStatus, statusCalls)
		}
		assertNoLibraryCallback(t, enqueued, "failed completion")
	})

	t.Run("stale canceled completion does not publish guide", func(t *testing.T) {
		log := &libraryScreenCallLog{}
		statusCalls := 0
		source := libraryLoadingSource(log, nil)
		source.status = func() library.IndexStatus {
			statusCalls++
			return library.IndexStatus{Indexed: true, BookCount: 124}
		}
		screen := &LibrarySearchPresenter{
			Source:      source,
			IndexStatus: library.IndexStatus{Indexed: true, BookCount: 7},
		}
		reindex, started, release, done := newBlockedLibraryIndex(t, nil)
		enqueue, enqueued := libraryLoadingCallbacks(64)
		screen.StartIndex(reindex, enqueue)
		t.Cleanup(screen.CancelIndex)
		loading := screen.Loading
		if loading == nil {
			t.Fatal("startIndex did not mark the screen loading")
		}
		ctx := receiveLibraryScreenEvent(t, started)
		if ctx == nil || ctx.Err() != nil {
			t.Fatalf("index operation context = %v", ctx.Err())
		}
		oldTick := receiveLibraryScreenEvent(t, enqueued)
		if oldTick == nil {
			t.Fatal("expected a captured frame callback")
		}
		release()
		completion := receiveLibraryScreenEvent(t, enqueued)
		if completion == nil {
			t.Fatal("nil index completion callback")
		}
		screen.CancelIndex()
		if screen.Loading != nil || screen.Pending || screen.Timer != nil || screen.Cancel != nil {
			t.Fatalf("cancel left loading=%+v pending=%t timer=%v cancel=%v",
				screen.Loading, screen.Pending, screen.Timer, screen.Cancel)
		}
		if !errors.Is(ctx.Err(), context.Canceled) {
			t.Fatalf("cancel left index context err = %v, want context.Canceled", ctx.Err())
		}
		completion()
		select {
		case <-done:
		default:
			t.Fatal("released blocker did not finish")
		}
		if statusCalls != 0 {
			t.Errorf("stale completion queried source status %d times, want 0", statusCalls)
		}
		if screen.IndexStatus != (library.IndexStatus{}) {
			t.Errorf("stale completion saved index status %+v, want zero", screen.IndexStatus)
		}
		if got := log.list(); len(got) != 0 {
			t.Fatalf("stale completion searched %q", got)
		}
		oldTick()
		if loading.Frame != 0 || screen.Loading != nil || screen.Pending || screen.Timer != nil ||
			statusCalls != 0 || screen.IndexStatus != (library.IndexStatus{}) {
			t.Fatalf("stale callbacks changed canceled screen: frame=%d loading=%+v pending=%t timer=%v statusCalls=%d status=%+v",
				loading.Frame, screen.Loading, screen.Pending, screen.Timer, statusCalls, screen.IndexStatus)
		}
		g := newLibraryScreenGUI(t)
		text := strings.Join(drawLibraryResultsLines(t, g, libraryLoadingTheme(), screen, 60, 12), "\n")
		for _, absent := range []string{"124 books", libraryGuidePromptFull, libraryGuidePromptCompact} {
			if strings.Contains(text, absent) {
				t.Errorf("stale canceled pane = %q, must not contain guide text %q", text, absent)
			}
		}
		assertNoLibraryCallback(t, enqueued, "stale canceled completion")
	})
}

func TestTC04_LibraryLoadingErrorPersistsUntilFreshScreen(t *testing.T) {
	log := &libraryScreenCallLog{}
	screen := &LibrarySearchPresenter{Source: libraryLoadingSource(log, []library.Entry{{ID: library.EntryID{Source: "stub", Key: "book.fb2"}}})}
	for _, ch := range "Ветер" {
		if !screen.Edit(0, ch) {
			t.Fatalf("editor rejected %q", ch)
		}
	}
	indexErr := errors.New("index failed: permission denied")
	reindex, started, release, done := newBlockedLibraryIndex(t, indexErr)
	enqueue, enqueued := libraryLoadingCallbacks(32)
	screen.StartIndex(reindex, enqueue)
	t.Cleanup(screen.CancelIndex)
	loading := screen.Loading
	if loading == nil {
		t.Fatal("startIndex did not mark the screen loading")
	}
	ctx := receiveLibraryScreenEvent(t, started)
	if ctx == nil || ctx.Err() != nil {
		t.Fatalf("index operation context = %v", ctx.Err())
	}
	oldTick := receiveLibraryScreenEvent(t, enqueued)
	if oldTick == nil {
		t.Fatal("expected a captured frame callback")
	}

	release()
	completion := receiveLibraryScreenEvent(t, enqueued)
	completion()
	select {
	case <-done:
	default:
		t.Fatal("released failing blocker did not finish")
	}
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatalf("error completion left index context err = %v, want context.Canceled", ctx.Err())
	}
	if !errors.Is(screen.IndexErr, indexErr) {
		t.Fatalf("screen.indexErr = %v, want %v", screen.IndexErr, indexErr)
	}
	if screen.Loading != nil || screen.Pending || screen.Timer != nil || screen.Cancel != nil ||
		!reflect.DeepEqual(screen.Results, LibrarySearchResult{}) {
		t.Fatalf("error completion left loading=%+v pending=%t timer=%v cancel=%v results=%+v",
			screen.Loading, screen.Pending, screen.Timer, screen.Cancel, screen.Results)
	}
	if got := log.list(); len(got) != 0 {
		t.Fatalf("index failure ran search %q", got)
	}

	r := AppPresenter{}
	theme := r.activeTheme()
	g := newLibraryScreenGUI(t)
	assertErrorPane := func(label string) {
		t.Helper()
		text := strings.Join(drawLibraryResultsLines(t, g, theme, screen, 60, 6), "\n")
		if !strings.Contains(text, indexErr.Error()) {
			t.Errorf("%s: results pane = %q, want index error %q", label, text, indexErr.Error())
		}
		if strings.Contains(text, "Loading") {
			t.Errorf("%s: results pane shows Loading: %q", label, text)
		}
		if strings.Contains(text, "Searching…") || strings.Contains(text, "No results") {
			t.Errorf("%s: results pane masks index error: %q", label, text)
		}
	}
	assertErrorPane("after index error")

	oldTick()
	if loading.Frame != 0 || screen.Loading != nil || !errors.Is(screen.IndexErr, indexErr) {
		t.Fatalf("stale frame after error: loadingFrame=%d loading=%+v indexErr=%v",
			loading.Frame, screen.Loading, screen.IndexErr)
	}
	if got := log.list(); len(got) != 0 {
		t.Fatalf("stale frame after error searched %q", got)
	}
	assertNoLibraryCallback(t, enqueued, "stale frame after index error")

	edits := []struct {
		label  string
		action func()
	}{
		{label: "edit character", action: func() {
			if !screen.Edit(0, '!') {
				t.Fatal("editor rejected character after index error")
			}
		}},
		{label: "edit backspace", action: func() {
			if !screen.Edit(gocui.KeyBackspace2, 0) {
				t.Fatal("editor rejected backspace after index error")
			}
		}},
		{label: "switch mode forward", action: func() {
			screen.SwitchMode(1)
		}},
		{label: "switch mode backward", action: func() {
			screen.SwitchMode(-1)
		}},
	}
	for _, edit := range edits {
		edit.action()
		screen.ScheduleSearch(enqueue)
		if !errors.Is(screen.IndexErr, indexErr) || screen.Loading != nil || screen.Pending ||
			screen.Timer != nil || screen.Cancel != nil {
			t.Fatalf("%s after index error: indexErr=%v loading=%+v pending=%t timer=%v cancel=%v",
				edit.label, screen.IndexErr, screen.Loading, screen.Pending, screen.Timer, screen.Cancel)
		}
		if got := log.list(); len(got) != 0 {
			t.Fatalf("%s after index error searched %q", edit.label, got)
		}
		assertNoLibraryCallback(t, enqueued, edit.label+" after index error")
		assertErrorPane(edit.label)
	}

	libraries := []library.RegistryEntry{
		{Name: "Other", Path: t.TempDir()},
		{Name: "Selected", Path: t.TempDir()},
	}
	position := OpenList{Selected: 1, Top: 0}
	closeReader := AppPresenter{Reader: Reader{Loaded: true},
		bookPath:  "origin.fb2",
		bookLabel: "Origin Book",

		libraryScreen: screen,
		opener: bookDialog{BookLibrariesPresenter: LibrariesPresenter{Libraries: libraries, LibrariesList: position},
			Active: true,
			Tab:    LibrariesTab,
			Tabs:   []BookTab{FilesTab, LibrariesTab},
		},
	}
	if err := terminalForTest(&closeReader).escapeLibraryScreen(g); err != nil {
		t.Fatal(err)
	}
	if closeReader.libraryScreen != nil {
		t.Fatalf("Esc left library screen active: %+v", closeReader.libraryScreen)
	}
	if !closeReader.opener.Active || closeReader.opener.Tab != LibrariesTab ||
		!reflect.DeepEqual(closeReader.opener.Libraries, libraries) ||
		closeReader.opener.LibrariesList != position ||
		closeReader.bookPath != "origin.fb2" || closeReader.bookLabel != "Origin Book" || !closeReader.Loaded {
		t.Fatalf("Esc lost dialog/book state: dialog=%+v path=%q label=%q loaded=%t",
			closeReader.opener, closeReader.bookPath, closeReader.bookLabel, closeReader.Loaded)
	}

	if err := terminalForTest(&closeReader).selectBook(nil); err != nil {
		t.Fatal(err)
	}
	fresh := closeReader.libraryScreen
	if fresh == nil || fresh == screen {
		t.Fatalf("reopened library screen = %+v, want a fresh screen", fresh)
	}
	if fresh.Entry != libraries[position.Selected] || fresh.Query != "" ||
		fresh.Mode != LibrarySearchAll || fresh.Order != library.BookOrderAuthor ||
		fresh.IndexErr != nil || fresh.Loading != nil ||
		!reflect.DeepEqual(fresh.Results, LibrarySearchResult{}) {
		t.Fatalf("fresh screen = %+v, want selected registry entry with empty all-mode author-order state", fresh)
	}
	freshLog := &libraryScreenCallLog{}
	fresh.Source = libraryLoadingSource(freshLog, nil)
	freshReindex, freshStarted, _, _ := newBlockedLibraryIndex(t, nil)
	freshEnqueue, _ := libraryLoadingCallbacks(32)
	fresh.StartIndex(freshReindex, freshEnqueue)
	t.Cleanup(fresh.CancelIndex)
	freshCtx := receiveLibraryScreenEvent(t, freshStarted)
	if freshCtx == nil || freshCtx.Err() != nil {
		t.Fatalf("fresh screen attempt context = %v, want active new attempt", freshCtx.Err())
	}
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatalf("old attempt context = %v, want canceled", ctx.Err())
	}
	if fresh.Loading == nil || fresh.Loading.Frame != 0 {
		t.Fatalf("fresh screen loading = %+v, want frame 0", fresh.Loading)
	}
	if got := freshLog.list(); len(got) != 0 {
		t.Fatalf("fresh screen start searched %q", got)
	}
}

func TestTC05_LibraryLoadingStaleCallbacksAfterEscapeAndReopen(t *testing.T) {
	for _, tc := range []struct {
		name            string
		queueCompletion bool
	}{
		{name: "operation still blocked", queueCompletion: false},
		{name: "success already queued", queueCompletion: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			oldLog := &libraryScreenCallLog{}
			oldScreen := &LibrarySearchPresenter{
				Order: LibraryDefaultOrder,
				Source: libraryLoadingSource(oldLog, []library.Entry{{
					ID: library.EntryID{Source: "old", Key: "old.fb2"},
				}}),
			}
			for _, ch := range "старое" {
				if !oldScreen.Edit(0, ch) {
					t.Fatalf("old editor rejected %q", ch)
				}
			}
			oldReindex, oldStarted, oldRelease, oldDone := newBlockedLibraryIndex(t, nil)
			oldEnqueue, oldEnqueued := libraryLoadingCallbacks(32)
			oldScreen.StartIndex(oldReindex, oldEnqueue)
			t.Cleanup(oldScreen.CancelIndex)
			oldLoading := oldScreen.Loading
			if oldLoading == nil {
				t.Fatal("old screen did not start loading")
			}
			oldCtx := receiveLibraryScreenEvent(t, oldStarted)
			if oldCtx == nil || oldCtx.Err() != nil {
				t.Fatalf("old index context = %v", oldCtx.Err())
			}
			oldTick := receiveLibraryScreenEvent(t, oldEnqueued)
			if oldTick == nil {
				t.Fatal("expected queued old frame callback")
			}
			var oldCompletion func()
			if tc.queueCompletion {
				oldRelease()
				oldCompletion = receiveLibraryScreenEvent(t, oldEnqueued)
				if oldCompletion == nil {
					t.Fatal("expected queued old completion callback")
				}
				select {
				case <-oldDone:
				default:
					t.Fatal("old worker did not finish after release")
				}
			}
			if oldScreen.Loading != oldLoading || oldLoading.Frame != 0 {
				t.Fatalf("queued old callbacks applied before delivery: loading=%v frame=%d",
					oldScreen.Loading != oldLoading, oldLoading.Frame)
			}

			libraries := []library.RegistryEntry{
				{Name: "Other", Path: t.TempDir()},
				{Name: "Selected", Path: t.TempDir()},
			}
			position := OpenList{Selected: 1, Top: 0}
			r := AppPresenter{Reader: Reader{Loaded: true},
				bookPath:  "current.fb2",
				bookLabel: "Current Book",

				libraryScreen: oldScreen,
				opener: bookDialog{BookLibrariesPresenter: LibrariesPresenter{Libraries: libraries, LibrariesList: position},
					Active: true,
					Tab:    LibrariesTab,
					Tabs:   []BookTab{FilesTab, LibrariesTab},
				},
			}
			g := newLibraryScreenGUI(t)
			if err := terminalForTest(&r).escapeLibraryScreen(g); err != nil {
				t.Fatal(err)
			}
			if r.libraryScreen != nil {
				t.Fatalf("Esc left library screen active: %+v", r.libraryScreen)
			}
			if !errors.Is(oldCtx.Err(), context.Canceled) {
				t.Fatalf("Esc left old index context err = %v, want context.Canceled", oldCtx.Err())
			}
			if oldScreen.Loading != nil || oldScreen.Pending || oldScreen.Timer != nil || oldScreen.Cancel != nil {
				t.Fatalf("Esc left old screen loading=%+v pending=%t timer=%v cancel=%v",
					oldScreen.Loading, oldScreen.Pending, oldScreen.Timer, oldScreen.Cancel)
			}
			if !r.opener.Active || r.opener.Tab != LibrariesTab ||
				!reflect.DeepEqual(r.opener.Libraries, libraries) ||
				r.opener.LibrariesList != position ||
				r.bookPath != "current.fb2" || r.bookLabel != "Current Book" || !r.Loaded {
				t.Fatalf("Esc lost registry/book state: dialog=%+v path=%q label=%q loaded=%t",
					r.opener, r.bookPath, r.bookLabel, r.Loaded)
			}

			if err := terminalForTest(&r).selectBook(nil); err != nil {
				t.Fatal(err)
			}
			fresh := r.libraryScreen
			if fresh == nil || fresh == oldScreen {
				t.Fatalf("reopened library screen = %+v, want a fresh screen", fresh)
			}
			if fresh.Entry != libraries[position.Selected] || fresh.Query != "" ||
				fresh.Mode != LibrarySearchAll || fresh.Order != library.BookOrderAuthor || fresh.IndexErr != nil ||
				!reflect.DeepEqual(fresh.Results, LibrarySearchResult{}) {
				t.Fatalf("reopened screen = %+v, want selected registry entry with empty all-mode author-order state", fresh)
			}

			freshLog := &libraryScreenCallLog{}
			fresh.Source = libraryLoadingSource(freshLog, []library.Entry{{
				ID: library.EntryID{Source: "fresh", Key: "fresh.fb2"},
			}})
			freshReindex, freshStarted, _, _ := newBlockedLibraryIndex(t, nil)
			freshEnqueue, freshEnqueued := libraryLoadingCallbacks(32)
			fresh.StartIndex(freshReindex, freshEnqueue)
			t.Cleanup(fresh.CancelIndex)
			freshCtx := receiveLibraryScreenEvent(t, freshStarted)
			if freshCtx == nil || freshCtx.Err() != nil {
				t.Fatalf("fresh index context = %v", freshCtx.Err())
			}
			freshLoad := fresh.Loading
			if freshLoad == nil || freshLoad.Frame != 0 || freshLoad == oldLoading {
				t.Fatalf("fresh screen loading = %+v, want distinct frame 0 load", fresh.Loading)
			}
			freshTick := receiveLibraryScreenEvent(t, freshEnqueued)
			if freshTick == nil {
				t.Fatal("expected captured fresh frame callback")
			}

			oldTick()
			if oldCompletion != nil {
				oldCompletion()
			}
			if oldLoading.Frame != 0 || oldScreen.Loading != nil || oldScreen.Pending ||
				oldScreen.Timer != nil || oldScreen.Cancel != nil || oldScreen.IndexErr != nil {
				t.Fatalf("stale old callbacks changed old screen: loadingFrame=%d loading=%+v pending=%t timer=%v cancel=%v indexErr=%v",
					oldLoading.Frame, oldScreen.Loading, oldScreen.Pending, oldScreen.Timer, oldScreen.Cancel, oldScreen.IndexErr)
			}
			if got := oldLog.list(); len(got) != 0 {
				t.Fatalf("old callbacks started search %q", got)
			}
			assertNoLibraryCallback(t, oldEnqueued, "old callbacks after Esc")
			oldText := strings.Join(drawLibraryResultsLines(t, g, libraryLoadingTheme(), oldScreen, 40, 6), "\n")
			if strings.Contains(oldText, "Loading") {
				t.Errorf("old screen rendered loading after stale callbacks: %q", oldText)
			}

			if fresh.Loading != freshLoad || freshLoad.Frame != 0 || freshCtx.Err() != nil {
				t.Fatalf("stale old callbacks changed fresh screen: loading=%v frame=%d ctxErr=%v",
					fresh.Loading != freshLoad, freshLoad.Frame, freshCtx.Err())
			}
			if fresh.Pending || fresh.Timer != nil || fresh.Cancel != nil ||
				!reflect.DeepEqual(fresh.Results, LibrarySearchResult{}) {
				t.Fatalf("stale old callbacks changed fresh search state: pending=%t timer=%v cancel=%v results=%+v",
					fresh.Pending, fresh.Timer, fresh.Cancel, fresh.Results)
			}
			if got := freshLog.list(); len(got) != 0 {
				t.Fatalf("stale old callbacks searched fresh screen %q", got)
			}
			assertLibraryLoadingFrame(t, g, libraryLoadingTheme(), fresh, 20, 5, '|', "fresh screen after old callbacks")
			// Leave freshTick unapplied so the fresh animation does not advance.
		})
	}
}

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
	r := reader{}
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

func drawLibraryResultsLines(t *testing.T, g *gocui.Gui, theme Theme, screen *libraryScreen, columns, rows int) []string {
	t.Helper()
	x, y := 2, 2
	if err := drawLibraryResultsPane(g, theme, screen, x, y, columns+2, rows+2); err != nil {
		t.Fatalf("draw results pane interior %dx%d: %v", columns, rows, err)
	}
	view, err := g.View(libraryResultsView)
	if err != nil {
		t.Fatalf("results view after draw: %v", err)
	}
	return view.BufferLines()
}

func assertLibraryLoadingFrame(t *testing.T, g *gocui.Gui, theme Theme, screen *libraryScreen, columns, rows int, glyph rune, label string) {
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

func assertBlankLibraryResultsPane(t *testing.T, g *gocui.Gui, theme Theme, screen *libraryScreen, columns, rows int, label string) {
	t.Helper()
	for row, line := range drawLibraryResultsLines(t, g, theme, screen, columns, rows) {
		if strings.TrimSpace(line) != "" {
			t.Errorf("%s: row %d = %q, want blank results pane", label, row, line)
		}
	}
}

func TestTC01_LibraryLoadingSpinnerCentersAndAdvances(t *testing.T) {
	log := &libraryScreenCallLog{}
	screen := &libraryScreen{source: libraryLoadingSource(log, nil)}
	reindex, started, _, _ := newBlockedLibraryIndex(t, nil)
	enqueue, enqueued := libraryLoadingCallbacks(32)
	screen.startIndex(reindex, enqueue)
	t.Cleanup(screen.cancelIndex)

	if screen.loading == nil {
		t.Fatal("startIndex did not mark the screen loading")
	}
	if screen.loading.frame != 0 {
		t.Fatalf("initial loading frame = %d, want 0", screen.loading.frame)
	}
	if screen.query != "" || screen.mode != librarySearchAll || screen.pending ||
		screen.indexErr != nil || !reflect.DeepEqual(screen.results, librarySearchResult{}) {
		t.Fatalf("startIndex changed screen state: query=%q mode=%v pending=%t indexErr=%v results=%+v",
			screen.query, screen.mode, screen.pending, screen.indexErr, screen.results)
	}
	ctx := receiveLibraryScreenEvent(t, started)
	if ctx == nil || ctx.Err() != nil {
		t.Fatalf("index operation context before input = %v", ctx.Err())
	}
	if got := log.list(); len(got) != 0 {
		t.Fatalf("indexing started search calls %q", got)
	}

	r := reader{}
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

	if err := r.drawLibrarySearchPane(g, theme, screen, 2, 2, 60); err != nil {
		t.Fatal(err)
	}
	input, err := g.View(librarySearchView)
	if err != nil {
		t.Fatal(err)
	}
	if row := strings.TrimRight(libraryFormRow(input, 0), " "); row != " Search:" {
		t.Errorf("search input row while loading = %q, want %q", row, " Search:")
	}
	if x, y := input.Cursor(); x != 9 || y != 0 {
		t.Errorf("search cursor while loading = (%d, %d), want (9, 0)", x, y)
	}
	searchFrame, err := g.View(librarySearchView + "-frame")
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
	resultsFrame, err := gResults.View(libraryResultsView + "-frame")
	if err != nil {
		t.Fatal(err)
	}
	if top := libraryFormRow(resultsFrame, 0); !strings.HasPrefix(top, "╭[Books]") {
		t.Errorf("results frame border while loading = %q, want section title prefix", top)
	}

	screen.move(1)
	screen.move(-1)
	if entry, ok := screen.selectedBook(); ok {
		t.Errorf("loading screen selected book %v", entry.ID)
	}
	enterReader := reader{libraryScreen: screen}
	if err := enterReader.openLibraryResult(gResults); err != nil {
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
		if screen.loading == nil {
			t.Fatalf("step %d: applying frame cleared loading", step)
		}
		if wantFrame := step % len(frames); screen.loading.frame != wantFrame {
			t.Errorf("step %d: loading frame = %d, want %d", step, screen.loading.frame, wantFrame)
		}
		interior := interiors[step%len(interiors)]
		assertLibraryLoadingFrame(t, g, theme, screen, interior.columns, interior.rows, wantGlyph,
			"step "+interior.name)
	}

	withheld := receiveLibraryScreenEvent(t, enqueued)
	if withheld == nil {
		t.Fatal("expected a queued frame callback after wrapping")
	}
	if screen.loading == nil || screen.loading.frame != 0 {
		t.Fatalf("wrapped loading state = %+v, want frame 0", screen.loading)
	}
	assertLibraryLoadingFrame(t, g, theme, screen, 15, 4, '|', "after frame wrap")
	// Hold the queued tick and verify no successor is armed until it applies.
	time.Sleep(400 * time.Millisecond)
	assertNoLibraryCallback(t, enqueued, "successor while frame withheld")
	if screen.loading == nil || screen.loading.frame != 0 {
		t.Fatalf("withheld frame changed loading state = %+v, want frame 0", screen.loading)
	}
	assertLibraryLoadingFrame(t, g, theme, screen, 15, 4, '|', "while frame withheld")

	withheld()
	if screen.loading == nil || screen.loading.frame != 1 {
		t.Fatalf("applying withheld frame left loading = %+v, want frame 1", screen.loading)
	}
	assertLibraryLoadingFrame(t, g, theme, screen, 15, 4, '/', "after applying withheld frame")
	next := receiveLibraryScreenEvent(t, enqueued)
	if next == nil {
		t.Fatal("applying withheld frame did not resume the animation")
	}
	next()
	if screen.loading == nil || screen.loading.frame != 2 {
		t.Fatalf("successor frame left loading = %+v, want frame 2", screen.loading)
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
	screen := &libraryScreen{source: source, order: libraryDefaultOrder}
	reindex, started, release, _ := newBlockedLibraryIndex(t, nil)
	enqueue, enqueued := libraryLoadingCallbacks(32)
	screen.startIndex(reindex, enqueue)
	t.Cleanup(screen.cancelIndex)
	loading := screen.loading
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
		if !screen.edit(edit.key, edit.ch) {
			t.Fatalf("editor rejected (%v, %q)", edit.key, edit.ch)
		}
		screen.scheduleSearch(enqueue)
	}
	for _, step := range []int{1, 1, -1, 1, 1} {
		screen.switchMode(step)
		screen.scheduleSearch(enqueue)
	}
	if screen.query != "Ветер" || screen.mode != librarySearchTitles {
		t.Fatalf("edited loaded screen = query %q mode %v, want %q and %v",
			screen.query, screen.mode, "Ветер", librarySearchTitles)
	}
	if screen.loading != loading || loading.frame != 0 || ctx.Err() != nil {
		t.Fatalf("edits changed loading=%v frame=%d ctxErr=%v",
			screen.loading != loading, loading.frame, ctx.Err())
	}
	if screen.pending || screen.timer != nil || screen.cancel != nil ||
		!reflect.DeepEqual(screen.results, librarySearchResult{}) {
		t.Fatalf("edits while loading left pending=%t timer=%v cancel=%v results=%+v",
			screen.pending, screen.timer, screen.cancel, screen.results)
	}
	if got := log.list(); len(got) != 0 {
		t.Fatalf("edits or mode changes while loading searched %q", got)
	}
	assertNoLibraryCallback(t, enqueued, "edits and mode changes while loading")

	r := reader{}
	theme := r.activeTheme()
	g := newLibraryScreenGUI(t)
	if err := r.drawLibrarySearchPane(g, theme, screen, 2, 2, 60); err != nil {
		t.Fatal(err)
	}
	input, err := g.View(librarySearchView)
	if err != nil {
		t.Fatal(err)
	}
	if row := strings.TrimRight(libraryFormRow(input, 0), " "); row != " Search: Ветер" {
		t.Errorf("search input row while loading = %q, want %q", row, " Search: Ветер")
	}
	if x, y := input.Cursor(); x != 14 || y != 0 {
		t.Errorf("search cursor after edits while loading = (%d, %d), want (14, 0)", x, y)
	}
	searchFrame, err := g.View(librarySearchView + "-frame")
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
	if screen.loading != nil || screen.indexErr != nil {
		t.Fatalf("completion left loading=%+v indexErr=%v", screen.loading, screen.indexErr)
	}
	if !screen.pending || screen.timer == nil || screen.cancel == nil ||
		!reflect.DeepEqual(screen.results, librarySearchResult{}) {
		t.Fatalf("completion search state: pending=%t timer=%v cancel=%v results=%+v",
			screen.pending, screen.timer, screen.cancel, screen.results)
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
	if screen.pending || screen.timer != nil || screen.cancel != nil ||
		screen.results.err != nil || !reflect.DeepEqual(screen.results.books, found) {
		t.Fatalf("search completion: pending=%t timer=%v cancel=%v results=%+v",
			screen.pending, screen.timer, screen.cancel, screen.results)
	}
	if got := log.list(); len(got) != 1 || got[0] != "titles:Ветер" {
		t.Fatalf("search calls after index success = %q, want [titles:Ветер]", got)
	}
	resultText := strings.Join(drawLibraryResultsLines(t, g, theme, screen, 50, 6), "\n")
	if !strings.Contains(resultText, "Найденная книга") {
		t.Errorf("result pane = %q, want resulting book", resultText)
	}
	resultsFrame, err := g.View(libraryResultsView + "-frame")
	if err != nil {
		t.Fatal(err)
	}
	if top := libraryFormRow(resultsFrame, 0); !strings.Contains(top, "[!] [Books] 1 INPX: 1 files, 2 rows skipped") {
		t.Errorf("results frame after successful search = %q, want counted English INPX warning", top)
	}

	oldTick()
	if loading.frame != 0 || screen.loading != nil || screen.pending || screen.timer != nil {
		t.Fatalf("stale frame callback changed completed screen: loadingFrame=%d loading=%+v pending=%t timer=%v",
			loading.frame, screen.loading, screen.pending, screen.timer)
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
				screen := &libraryScreen{
					source:      source,
					query:       tc.query,
					indexStatus: library.IndexStatus{Indexed: true, BookCount: 999},
				}
				reindex, started, release, done := newBlockedLibraryIndex(t, nil)
				enqueue, enqueued := libraryLoadingCallbacks(64)
				screen.startIndex(reindex, enqueue)
				t.Cleanup(screen.cancelIndex)
				loading := screen.loading
				if loading == nil {
					t.Fatal("startIndex did not mark the screen loading")
				}
				if screen.indexStatus != (library.IndexStatus{}) {
					t.Errorf("startIndex did not reset saved index status: %+v", screen.indexStatus)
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
				if screen.loading != nil || screen.indexErr != nil || screen.pending ||
					screen.timer != nil || screen.cancel != nil ||
					!reflect.DeepEqual(screen.results, librarySearchResult{}) {
					t.Fatalf("blank success left loading=%+v indexErr=%v pending=%t timer=%v cancel=%v results=%+v",
						screen.loading, screen.indexErr, screen.pending, screen.timer, screen.cancel, screen.results)
				}
				if statusCalls != 1 {
					t.Errorf("successful completion queried source status %d times, want 1", statusCalls)
				}
				if screen.indexStatus != published {
					t.Errorf("saved index status = %+v, want %+v", screen.indexStatus, published)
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
				if loading.frame != 0 || screen.loading != nil || screen.pending || screen.timer != nil ||
					screen.indexStatus != published {
					t.Fatalf("stale frame callback after blank success: loadingFrame=%d loading=%+v pending=%t timer=%v status=%+v",
						loading.frame, screen.loading, screen.pending, screen.timer, screen.indexStatus)
				}
				if statusCalls != beforeDrawCalls {
					t.Errorf("stale frame callback queried source status %d -> %d", beforeDrawCalls, statusCalls)
				}
				if got := log.list(); len(got) != 0 {
					t.Fatalf("stale callback searched %q", got)
				}
				if screen.query != tc.query {
					t.Errorf("blank success changed query from %q to %q", tc.query, screen.query)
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
		screen := &libraryScreen{
			source:      source,
			indexStatus: library.IndexStatus{Indexed: true, BookCount: 7},
		}
		reindex, started, release, done := newBlockedLibraryIndex(t, indexErr)
		enqueue, enqueued := libraryLoadingCallbacks(64)
		screen.startIndex(reindex, enqueue)
		t.Cleanup(screen.cancelIndex)
		if screen.loading == nil {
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
		if !errors.Is(screen.indexErr, indexErr) {
			t.Fatalf("screen.indexErr = %v, want %v", screen.indexErr, indexErr)
		}
		if statusCalls != 0 {
			t.Errorf("failed completion queried source status %d times, want 0", statusCalls)
		}
		if screen.indexStatus != (library.IndexStatus{}) {
			t.Errorf("failed completion saved index status %+v, want zero", screen.indexStatus)
		}
		if screen.loading != nil || screen.pending || screen.timer != nil || screen.cancel != nil {
			t.Fatalf("error completion left loading=%+v pending=%t timer=%v cancel=%v",
				screen.loading, screen.pending, screen.timer, screen.cancel)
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
		if screen.loading != nil || screen.indexStatus != (library.IndexStatus{}) || statusCalls != 0 {
			t.Fatalf("stale tick after failure: loading=%+v status=%+v statusCalls=%d",
				screen.loading, screen.indexStatus, statusCalls)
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
		screen := &libraryScreen{
			source:      source,
			indexStatus: library.IndexStatus{Indexed: true, BookCount: 7},
		}
		reindex, started, release, done := newBlockedLibraryIndex(t, nil)
		enqueue, enqueued := libraryLoadingCallbacks(64)
		screen.startIndex(reindex, enqueue)
		t.Cleanup(screen.cancelIndex)
		loading := screen.loading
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
		screen.cancelIndex()
		if screen.loading != nil || screen.pending || screen.timer != nil || screen.cancel != nil {
			t.Fatalf("cancel left loading=%+v pending=%t timer=%v cancel=%v",
				screen.loading, screen.pending, screen.timer, screen.cancel)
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
		if screen.indexStatus != (library.IndexStatus{}) {
			t.Errorf("stale completion saved index status %+v, want zero", screen.indexStatus)
		}
		if got := log.list(); len(got) != 0 {
			t.Fatalf("stale completion searched %q", got)
		}
		oldTick()
		if loading.frame != 0 || screen.loading != nil || screen.pending || screen.timer != nil ||
			statusCalls != 0 || screen.indexStatus != (library.IndexStatus{}) {
			t.Fatalf("stale callbacks changed canceled screen: frame=%d loading=%+v pending=%t timer=%v statusCalls=%d status=%+v",
				loading.frame, screen.loading, screen.pending, screen.timer, statusCalls, screen.indexStatus)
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
	screen := &libraryScreen{source: libraryLoadingSource(log, []library.Entry{{ID: library.EntryID{Source: "stub", Key: "book.fb2"}}})}
	for _, ch := range "Ветер" {
		if !screen.edit(0, ch) {
			t.Fatalf("editor rejected %q", ch)
		}
	}
	indexErr := errors.New("index failed: permission denied")
	reindex, started, release, done := newBlockedLibraryIndex(t, indexErr)
	enqueue, enqueued := libraryLoadingCallbacks(32)
	screen.startIndex(reindex, enqueue)
	t.Cleanup(screen.cancelIndex)
	loading := screen.loading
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
	if !errors.Is(screen.indexErr, indexErr) {
		t.Fatalf("screen.indexErr = %v, want %v", screen.indexErr, indexErr)
	}
	if screen.loading != nil || screen.pending || screen.timer != nil || screen.cancel != nil ||
		!reflect.DeepEqual(screen.results, librarySearchResult{}) {
		t.Fatalf("error completion left loading=%+v pending=%t timer=%v cancel=%v results=%+v",
			screen.loading, screen.pending, screen.timer, screen.cancel, screen.results)
	}
	if got := log.list(); len(got) != 0 {
		t.Fatalf("index failure ran search %q", got)
	}

	r := reader{}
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
	if loading.frame != 0 || screen.loading != nil || !errors.Is(screen.indexErr, indexErr) {
		t.Fatalf("stale frame after error: loadingFrame=%d loading=%+v indexErr=%v",
			loading.frame, screen.loading, screen.indexErr)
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
			if !screen.edit(0, '!') {
				t.Fatal("editor rejected character after index error")
			}
		}},
		{label: "edit backspace", action: func() {
			if !screen.edit(gocui.KeyBackspace2, 0) {
				t.Fatal("editor rejected backspace after index error")
			}
		}},
		{label: "switch mode forward", action: func() {
			screen.switchMode(1)
		}},
		{label: "switch mode backward", action: func() {
			screen.switchMode(-1)
		}},
	}
	for _, edit := range edits {
		edit.action()
		screen.scheduleSearch(enqueue)
		if !errors.Is(screen.indexErr, indexErr) || screen.loading != nil || screen.pending ||
			screen.timer != nil || screen.cancel != nil {
			t.Fatalf("%s after index error: indexErr=%v loading=%+v pending=%t timer=%v cancel=%v",
				edit.label, screen.indexErr, screen.loading, screen.pending, screen.timer, screen.cancel)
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
	position := openList{selected: 1, top: 0}
	closeReader := reader{
		bookPath:      "origin.fb2",
		bookLabel:     "Origin Book",
		loaded:        true,
		libraryScreen: screen,
		opener: bookDialog{
			active:        true,
			tab:           librariesTab,
			tabs:          []bookTab{filesTab, librariesTab},
			libraries:     libraries,
			librariesList: position,
		},
	}
	if err := closeReader.escapeLibraryScreen(g); err != nil {
		t.Fatal(err)
	}
	if closeReader.libraryScreen != nil {
		t.Fatalf("Esc left library screen active: %+v", closeReader.libraryScreen)
	}
	if !closeReader.opener.active || closeReader.opener.tab != librariesTab ||
		!reflect.DeepEqual(closeReader.opener.libraries, libraries) ||
		closeReader.opener.librariesList != position ||
		closeReader.bookPath != "origin.fb2" || closeReader.bookLabel != "Origin Book" || !closeReader.loaded {
		t.Fatalf("Esc lost dialog/book state: dialog=%+v path=%q label=%q loaded=%t",
			closeReader.opener, closeReader.bookPath, closeReader.bookLabel, closeReader.loaded)
	}

	if err := closeReader.selectBook(nil); err != nil {
		t.Fatal(err)
	}
	fresh := closeReader.libraryScreen
	if fresh == nil || fresh == screen {
		t.Fatalf("reopened library screen = %+v, want a fresh screen", fresh)
	}
	if fresh.entry != libraries[position.selected] || fresh.query != "" ||
		fresh.mode != librarySearchAll || fresh.order != library.BookOrderAuthor ||
		fresh.indexErr != nil || fresh.loading != nil ||
		!reflect.DeepEqual(fresh.results, librarySearchResult{}) {
		t.Fatalf("fresh screen = %+v, want selected registry entry with empty all-mode author-order state", fresh)
	}
	freshLog := &libraryScreenCallLog{}
	fresh.source = libraryLoadingSource(freshLog, nil)
	freshReindex, freshStarted, _, _ := newBlockedLibraryIndex(t, nil)
	freshEnqueue, _ := libraryLoadingCallbacks(32)
	fresh.startIndex(freshReindex, freshEnqueue)
	t.Cleanup(fresh.cancelIndex)
	freshCtx := receiveLibraryScreenEvent(t, freshStarted)
	if freshCtx == nil || freshCtx.Err() != nil {
		t.Fatalf("fresh screen attempt context = %v, want active new attempt", freshCtx.Err())
	}
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatalf("old attempt context = %v, want canceled", ctx.Err())
	}
	if fresh.loading == nil || fresh.loading.frame != 0 {
		t.Fatalf("fresh screen loading = %+v, want frame 0", fresh.loading)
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
			oldScreen := &libraryScreen{
				order: libraryDefaultOrder,
				source: libraryLoadingSource(oldLog, []library.Entry{{
					ID: library.EntryID{Source: "old", Key: "old.fb2"},
				}}),
			}
			for _, ch := range "старое" {
				if !oldScreen.edit(0, ch) {
					t.Fatalf("old editor rejected %q", ch)
				}
			}
			oldReindex, oldStarted, oldRelease, oldDone := newBlockedLibraryIndex(t, nil)
			oldEnqueue, oldEnqueued := libraryLoadingCallbacks(32)
			oldScreen.startIndex(oldReindex, oldEnqueue)
			t.Cleanup(oldScreen.cancelIndex)
			oldLoading := oldScreen.loading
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
			if oldScreen.loading != oldLoading || oldLoading.frame != 0 {
				t.Fatalf("queued old callbacks applied before delivery: loading=%v frame=%d",
					oldScreen.loading != oldLoading, oldLoading.frame)
			}

			libraries := []library.RegistryEntry{
				{Name: "Other", Path: t.TempDir()},
				{Name: "Selected", Path: t.TempDir()},
			}
			position := openList{selected: 1, top: 0}
			r := reader{
				bookPath:      "current.fb2",
				bookLabel:     "Current Book",
				loaded:        true,
				libraryScreen: oldScreen,
				opener: bookDialog{
					active:        true,
					tab:           librariesTab,
					tabs:          []bookTab{filesTab, librariesTab},
					libraries:     libraries,
					librariesList: position,
				},
			}
			g := newLibraryScreenGUI(t)
			if err := r.escapeLibraryScreen(g); err != nil {
				t.Fatal(err)
			}
			if r.libraryScreen != nil {
				t.Fatalf("Esc left library screen active: %+v", r.libraryScreen)
			}
			if !errors.Is(oldCtx.Err(), context.Canceled) {
				t.Fatalf("Esc left old index context err = %v, want context.Canceled", oldCtx.Err())
			}
			if oldScreen.loading != nil || oldScreen.pending || oldScreen.timer != nil || oldScreen.cancel != nil {
				t.Fatalf("Esc left old screen loading=%+v pending=%t timer=%v cancel=%v",
					oldScreen.loading, oldScreen.pending, oldScreen.timer, oldScreen.cancel)
			}
			if !r.opener.active || r.opener.tab != librariesTab ||
				!reflect.DeepEqual(r.opener.libraries, libraries) ||
				r.opener.librariesList != position ||
				r.bookPath != "current.fb2" || r.bookLabel != "Current Book" || !r.loaded {
				t.Fatalf("Esc lost registry/book state: dialog=%+v path=%q label=%q loaded=%t",
					r.opener, r.bookPath, r.bookLabel, r.loaded)
			}

			if err := r.selectBook(nil); err != nil {
				t.Fatal(err)
			}
			fresh := r.libraryScreen
			if fresh == nil || fresh == oldScreen {
				t.Fatalf("reopened library screen = %+v, want a fresh screen", fresh)
			}
			if fresh.entry != libraries[position.selected] || fresh.query != "" ||
				fresh.mode != librarySearchAll || fresh.order != library.BookOrderAuthor || fresh.indexErr != nil ||
				!reflect.DeepEqual(fresh.results, librarySearchResult{}) {
				t.Fatalf("reopened screen = %+v, want selected registry entry with empty all-mode author-order state", fresh)
			}

			freshLog := &libraryScreenCallLog{}
			fresh.source = libraryLoadingSource(freshLog, []library.Entry{{
				ID: library.EntryID{Source: "fresh", Key: "fresh.fb2"},
			}})
			freshReindex, freshStarted, _, _ := newBlockedLibraryIndex(t, nil)
			freshEnqueue, freshEnqueued := libraryLoadingCallbacks(32)
			fresh.startIndex(freshReindex, freshEnqueue)
			t.Cleanup(fresh.cancelIndex)
			freshCtx := receiveLibraryScreenEvent(t, freshStarted)
			if freshCtx == nil || freshCtx.Err() != nil {
				t.Fatalf("fresh index context = %v", freshCtx.Err())
			}
			freshLoad := fresh.loading
			if freshLoad == nil || freshLoad.frame != 0 || freshLoad == oldLoading {
				t.Fatalf("fresh screen loading = %+v, want distinct frame 0 load", fresh.loading)
			}
			freshTick := receiveLibraryScreenEvent(t, freshEnqueued)
			if freshTick == nil {
				t.Fatal("expected captured fresh frame callback")
			}

			oldTick()
			if oldCompletion != nil {
				oldCompletion()
			}
			if oldLoading.frame != 0 || oldScreen.loading != nil || oldScreen.pending ||
				oldScreen.timer != nil || oldScreen.cancel != nil || oldScreen.indexErr != nil {
				t.Fatalf("stale old callbacks changed old screen: loadingFrame=%d loading=%+v pending=%t timer=%v cancel=%v indexErr=%v",
					oldLoading.frame, oldScreen.loading, oldScreen.pending, oldScreen.timer, oldScreen.cancel, oldScreen.indexErr)
			}
			if got := oldLog.list(); len(got) != 0 {
				t.Fatalf("old callbacks started search %q", got)
			}
			assertNoLibraryCallback(t, oldEnqueued, "old callbacks after Esc")
			oldText := strings.Join(drawLibraryResultsLines(t, g, libraryLoadingTheme(), oldScreen, 40, 6), "\n")
			if strings.Contains(oldText, "Loading") {
				t.Errorf("old screen rendered loading after stale callbacks: %q", oldText)
			}

			if fresh.loading != freshLoad || freshLoad.frame != 0 || freshCtx.Err() != nil {
				t.Fatalf("stale old callbacks changed fresh screen: loading=%v frame=%d ctxErr=%v",
					fresh.loading != freshLoad, freshLoad.frame, freshCtx.Err())
			}
			if fresh.pending || fresh.timer != nil || fresh.cancel != nil ||
				!reflect.DeepEqual(fresh.results, librarySearchResult{}) {
				t.Fatalf("stale old callbacks changed fresh search state: pending=%t timer=%v cancel=%v results=%+v",
					fresh.pending, fresh.timer, fresh.cancel, fresh.results)
			}
			if got := freshLog.list(); len(got) != 0 {
				t.Fatalf("stale old callbacks searched fresh screen %q", got)
			}
			assertLibraryLoadingFrame(t, g, libraryLoadingTheme(), fresh, 20, 5, '|', "fresh screen after old callbacks")
			// Leave freshTick unapplied so the fresh animation does not advance.
		})
	}
}

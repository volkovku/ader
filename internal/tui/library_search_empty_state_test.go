package tui

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"

	"ader/internal/book"
	"ader/internal/library"

	"github.com/jroimartin/gocui"
)

const (
	libraryGuidePromptFull    = "Type in the field above to search."
	libraryGuidePromptCompact = "Type above"
)

var libraryGuideHints = []string{
	"Tab / Shift+Tab: Switch search tabs",
	"Up / Down: Move through results",
	"Enter: Open a group or the book menu",
	"Esc: Go back",
	"/: Return to search from the book list",
	"s: Sort books when the list is focused",
}

func libraryGuideFullCount(bookCount int) string {
	if bookCount == 1 {
		return "1 book in this library"
	}
	return fmt.Sprintf("%d books in this library", bookCount)
}

func libraryGuideCountCandidates(bookCount int) []string {
	if bookCount == 1 {
		return []string{"1 book in this library", "1 book", "1"}
	}
	return []string{
		fmt.Sprintf("%d books in this library", bookCount),
		fmt.Sprintf("%d books", bookCount),
		strconv.Itoa(bookCount),
	}
}

func expectedLibraryGuideRows(columns, rows, bookCount int) []string {
	if columns <= 0 || rows <= 0 {
		return nil
	}
	countLine := ""
	for _, candidate := range libraryGuideCountCandidates(bookCount) {
		if len(candidate) <= columns {
			countLine = candidate
			break
		}
	}
	prompt := libraryGuidePromptFull
	if len(prompt) > columns {
		prompt = libraryGuidePromptCompact
		if len(prompt) > columns {
			prompt = prompt[:columns]
		}
	}
	block := make([]string, 0, rows)
	if countLine != "" && rows > 1 {
		block = append(block, countLine)
	}
	block = append(block, prompt)
	remaining := rows - len(block)
	hints := make([]string, 0, len(libraryGuideHints))
	for _, hint := range libraryGuideHints {
		if len(hint) <= columns {
			hints = append(hints, hint)
		}
	}
	switch {
	case len(hints) > 0 && len(hints)+1 <= remaining:
		block = append(block, "")
		block = append(block, hints...)
	case len(hints) > 0 && remaining > 0:
		block = append(block, hints[:min(remaining, len(hints))]...)
	}
	top := (rows - len(block)) / 2
	out := make([]string, rows)
	for index, line := range block {
		if line == "" {
			continue
		}
		out[top+index] = strings.Repeat(" ", (columns-len(line))/2) + line
	}
	return out
}

func libraryGuideRowsMatch(lines []string, columns, rows, bookCount int) bool {
	if columns <= 0 || rows <= 0 {
		return false
	}
	for index := rows; index < len(lines); index++ {
		if strings.TrimSpace(lines[index]) != "" {
			return false
		}
	}
	want := expectedLibraryGuideRows(columns, rows, bookCount)
	for row := 0; row < rows; row++ {
		got := ""
		if row < len(lines) {
			got = strings.TrimRight(lines[row], " ")
		}
		if got != want[row] {
			return false
		}
	}
	return true
}

func assertLibraryGuideRows(t *testing.T, label string, lines []string, columns, rows, bookCount int) {
	t.Helper()
	if joined := strings.Join(lines, "\n"); strings.Contains(joined, "\x1b[") {
		t.Errorf("%s: guide contains ANSI escape sequences: %q", label, joined)
	}
	if columns <= 0 || rows <= 0 {
		if len(lines) != 0 {
			t.Errorf("%s: nonpositive interior %dx%d wrote %d lines: %q", label, columns, rows, len(lines), strings.Join(lines, "\n"))
		}
		return
	}
	for index := rows; index < len(lines); index++ {
		if strings.TrimSpace(lines[index]) != "" {
			t.Errorf("%s: row %d beyond %d-row interior = %q, want blank", label, index, rows, lines[index])
		}
	}
	want := expectedLibraryGuideRows(columns, rows, bookCount)
	for row := 0; row < rows; row++ {
		got := ""
		if row < len(lines) {
			got = strings.TrimRight(lines[row], " ")
		}
		if got != want[row] {
			t.Errorf("%s: %dx%d row %d = %q, want %q", label, columns, rows, row, got, want[row])
		}
	}
}

func libraryGuideTextRows(lines []string) []string {
	rows := make([]string, 0, len(lines))
	for _, line := range lines {
		if text := strings.TrimSpace(line); text != "" {
			rows = append(rows, text)
		}
	}
	return rows
}

func newLibraryGuideView(t *testing.T, columns, rows int) *gocui.View {
	t.Helper()
	g := &gocui.Gui{}
	view, err := g.SetView("library-search-guide", 0, 0, columns+1, rows+1)
	if err != nil && err != gocui.ErrUnknownView {
		t.Fatalf("create %dx%d guide view: %v", columns, rows, err)
	}
	if gotColumns, gotRows := view.Size(); gotColumns != columns || gotRows != rows {
		t.Fatalf("guide view size = %dx%d, want %dx%d", gotColumns, gotRows, columns, rows)
	}
	view.FgColor, view.BgColor = 17, 23
	return view
}

func TestLibrarySearchGuideStateTransitions(t *testing.T) {
	log := &libraryScreenCallLog{}
	published := library.IndexStatus{
		Indexed:          true,
		BookCount:        124,
		SkippedINPXFiles: 2,
		SkippedINPXRows:  3,
	}
	statusCalls := 0
	var releaseOnce sync.Once
	searchStarted := make(chan struct{}, 1)
	searchRelease := make(chan struct{})
	releaseSearch := func() { releaseOnce.Do(func() { close(searchRelease) }) }
	t.Cleanup(releaseSearch)

	source := libraryLoadingSource(log, nil)
	source.status = func() library.IndexStatus {
		statusCalls++
		return published
	}
	source.findBooks = func(ctx context.Context, text string, scope library.BookScope, order library.BookOrder) ([]library.Entry, int, error) {
		log.add(fmt.Sprintf("search:%s:%d", text, scope))
		if text == "missing" {
			searchStarted <- struct{}{}
			select {
			case <-ctx.Done():
				return nil, 0, ctx.Err()
			case <-searchRelease:
				return nil, 0, nil
			}
		}
		return nil, 0, nil
	}

	screen := &LibrarySearchPresenter{Source: source, Order: LibraryDefaultOrder}
	reindex, started, releaseIndex, done := newBlockedLibraryIndex(t, nil)
	enqueue, enqueued := libraryLoadingCallbacks(64)
	screen.StartIndex(reindex, enqueue)
	t.Cleanup(screen.CancelIndex)
	indexCtx := receiveLibraryScreenEvent(t, started)
	if indexCtx == nil || indexCtx.Err() != nil {
		t.Fatalf("index context = %v", indexCtx.Err())
	}
	if oldTick := receiveLibraryScreenEvent(t, enqueued); oldTick == nil {
		t.Fatal("expected a captured loading tick")
	}
	releaseIndex()
	completion := receiveLibraryScreenEvent(t, enqueued)
	if completion == nil {
		t.Fatal("nil index completion callback")
	}
	completion()
	select {
	case <-done:
	default:
		t.Fatal("released index did not finish")
	}
	if !errors.Is(indexCtx.Err(), context.Canceled) {
		t.Fatalf("successful completion left index context err = %v, want context.Canceled", indexCtx.Err())
	}
	if screen.Loading != nil || screen.IndexErr != nil || screen.Pending ||
		screen.Timer != nil || screen.Cancel != nil ||
		!reflect.DeepEqual(screen.Results, LibrarySearchResult{}) {
		t.Fatalf("indexed blank screen state: loading=%+v indexErr=%v pending=%t timer=%v cancel=%v results=%+v",
			screen.Loading, screen.IndexErr, screen.Pending, screen.Timer, screen.Cancel, screen.Results)
	}
	if statusCalls != 1 {
		t.Errorf("successful completion queried source status %d times, want 1", statusCalls)
	}
	if screen.IndexStatus != published {
		t.Errorf("saved index status = %+v, want %+v", screen.IndexStatus, published)
	}
	if got := log.list(); len(got) != 0 {
		t.Fatalf("blank index completion searched %q", got)
	}

	r := AppPresenter{}
	theme := r.activeTheme()
	g := newLibraryScreenGUI(t)
	drawPane := func(label string, columns, rows int) []string {
		t.Helper()
		before := statusCalls
		lines := drawLibraryResultsLines(t, g, theme, screen, columns, rows)
		if statusCalls != before {
			t.Errorf("%s: redraw queried source status %d -> %d", label, before, statusCalls)
		}
		return lines
	}

	tabs := []struct {
		mode   LibrarySearchMode
		title  string
		footer string
	}{
		{LibrarySearchAll, "[Books]", " Tab/Shift+Tab  Esc  Enter "},
		{LibrarySearchAuthors, "[Authors]", " Tab/Shift+Tab  Up/Down  Esc  Enter "},
		{LibrarySearchSeries, "[Series]", " Tab/Shift+Tab  Up/Down  Esc  Enter "},
		{LibrarySearchTitles, "[Books]", " Tab/Shift+Tab  Esc  Enter "},
	}
	for index, tab := range tabs {
		if index > 0 {
			screen.SwitchMode(1)
		}
		if screen.Mode != tab.mode || screen.Query != "" {
			t.Fatalf("tab %d state: mode=%v query=%q, want mode=%v blank query", index, screen.Mode, screen.Query, tab.mode)
		}
		screen.ScheduleSearch(enqueue)
		if screen.Pending || screen.Timer != nil {
			t.Errorf("%s: blank input scheduled a search", tab.title)
		}
		if got := log.list(); len(got) != 0 {
			t.Errorf("%s: blank tab change searched %q", tab.title, got)
		}
		assertNoLibraryCallback(t, enqueued, tab.title+" blank tab")
		lines := drawPane(tab.title+" blank guide", 60, 10)
		assertLibraryGuideRows(t, tab.title+" blank guide", lines, 60, 10, published.BookCount)
		frame, err := g.View(LibraryResultsView + "-frame")
		if err != nil {
			t.Fatalf("%s: results frame: %v", tab.title, err)
		}
		top := libraryFormRow(frame, 0)
		if !strings.Contains(top, tab.title) {
			t.Errorf("%s: results frame title = %q, want %q", tab.title, top, tab.title)
		}
		if strings.Contains(top, "INPX") || strings.Contains(top, "[!]") {
			t.Errorf("%s: guide frame title = %q, want no INPX warning from index snapshot", tab.title, top)
		}
		if bottom := libraryFormRow(frame, 11); !strings.Contains(bottom, tab.footer) {
			t.Errorf("%s: results frame footer = %q, want %q", tab.title, bottom, tab.footer)
		}
	}
	if screen.Mode != LibrarySearchTitles {
		t.Fatalf("tab walk ended in mode %v, want titles", screen.Mode)
	}
	screen.SwitchMode(1)

	for _, spaces := range []int{1, 3} {
		for i := 0; i < spaces; i++ {
			if !screen.Edit(gocui.KeySpace, 0) {
				t.Fatal("editor rejected space")
			}
		}
		screen.ScheduleSearch(enqueue)
		if screen.Pending || screen.Timer != nil {
			t.Errorf("%d spaces: blank query scheduled a search", spaces)
		}
		if got := log.list(); len(got) != 0 {
			t.Errorf("%d spaces: blank query searched %q", spaces, got)
		}
		assertNoLibraryCallback(t, enqueued, fmt.Sprintf("%d-space query", spaces))
		lines := drawPane(fmt.Sprintf("%d-space query", spaces), 60, 10)
		assertLibraryGuideRows(t, fmt.Sprintf("%d-space query", spaces), lines, 60, 10, published.BookCount)
	}
	for i := 0; i < 4; i++ {
		if !screen.Edit(gocui.KeyBackspace2, 0) {
			t.Fatal("editor rejected backspace while clearing spaces")
		}
	}
	screen.ScheduleSearch(enqueue)
	if screen.Query != "" || screen.Pending || screen.Timer != nil {
		t.Fatalf("cleared whitespace query state: query=%q pending=%t timer=%v", screen.Query, screen.Pending, screen.Timer)
	}
	assertNoLibraryCallback(t, enqueued, "cleared whitespace query")
	assertLibraryGuideRows(t, "cleared whitespace query", drawPane("cleared whitespace query", 60, 10), 60, 10, published.BookCount)

	const unmatched = "missing"
	for _, ch := range unmatched {
		if !screen.Edit(0, ch) {
			t.Fatalf("editor rejected %q", ch)
		}
	}
	screen.RequestSearch(0, library.EntryID{}, enqueue)
	receiveLibraryScreenEvent(t, searchStarted)
	if !screen.Pending {
		t.Fatal("nonblank query did not become pending")
	}
	pendingLines := drawPane("pending query", 60, 8)
	pendingText := strings.Join(pendingLines, "\n")
	if !strings.Contains(pendingText, "Searching…") {
		t.Errorf("pending pane = %q, want Searching…", pendingText)
	}
	for _, absent := range []string{
		libraryGuideFullCount(published.BookCount),
		libraryGuidePromptFull,
		libraryGuidePromptCompact,
		"No results",
	} {
		if strings.Contains(pendingText, absent) {
			t.Errorf("pending pane = %q, must not contain %q", pendingText, absent)
		}
	}

	releaseSearch()
	searchApply := receiveLibraryScreenEvent(t, enqueued)
	if searchApply == nil {
		t.Fatal("nil unmatched search callback")
	}
	searchApply()
	if screen.Pending || screen.Timer != nil || screen.Cancel != nil ||
		screen.Results.Err != nil || len(screen.Results.Books) != 0 {
		t.Fatalf("unmatched search result state: pending=%t timer=%v cancel=%v results=%+v",
			screen.Pending, screen.Timer, screen.Cancel, screen.Results)
	}
	if statusCalls != 2 {
		t.Errorf("successful search queried source status %d times, want 2 total", statusCalls)
	}
	unmatchedLines := drawPane("unmatched query", 60, 8)
	unmatchedText := strings.Join(unmatchedLines, "\n")
	if !strings.Contains(unmatchedText, "No results") {
		t.Errorf("unmatched pane = %q, want No results", unmatchedText)
	}
	for _, absent := range []string{libraryGuideFullCount(published.BookCount), libraryGuidePromptFull, libraryGuidePromptCompact} {
		if strings.Contains(unmatchedText, absent) {
			t.Errorf("unmatched pane = %q, must not contain guide text %q", unmatchedText, absent)
		}
	}
	frame, err := g.View(LibraryResultsView + "-frame")
	if err != nil {
		t.Fatalf("unmatched results frame: %v", err)
	}
	if top := libraryFormRow(frame, 0); !strings.Contains(top, "[!] [Books] INPX: 2 files, 3 rows skipped") {
		t.Errorf("unmatched results frame = %q, want preserved INPX warning", top)
	}

	for i := 0; i < len(unmatched); i++ {
		if !screen.Edit(gocui.KeyBackspace2, 0) {
			t.Fatal("editor rejected backspace while clearing query")
		}
	}
	screen.ScheduleSearch(enqueue)
	if screen.Query != "" || screen.Pending || screen.Timer != nil ||
		!reflect.DeepEqual(screen.Results, LibrarySearchResult{}) {
		t.Fatalf("cleared query state: query=%q pending=%t timer=%v results=%+v",
			screen.Query, screen.Pending, screen.Timer, screen.Results)
	}
	assertNoLibraryCallback(t, enqueued, "cleared nonblank query")
	clearedLines := drawPane("cleared query", 60, 10)
	assertLibraryGuideRows(t, "cleared query", clearedLines, 60, 10, published.BookCount)
	if got := log.list(); len(got) != 1 || got[0] != "search:missing:0" {
		t.Errorf("search calls after blank/switch/unmatched/clear = %q, want [search:missing:0]", got)
	}

	base := *screen
	drawClone := func(label string, clone *LibrarySearchPresenter, columns, rows int) []string {
		t.Helper()
		cloneGraph := newLibraryScreenGUI(t)
		before := statusCalls
		lines := drawLibraryResultsLines(t, cloneGraph, theme, clone, columns, rows)
		if statusCalls != before {
			t.Errorf("%s: draw queried source status %d -> %d", label, before, statusCalls)
		}
		return lines
	}

	indexFailure := base
	indexFailure.IndexErr = errors.New("index failed")
	indexFailureText := strings.Join(drawClone("index error", &indexFailure, 60, 6), "\n")
	if !strings.Contains(indexFailureText, "index failed") {
		t.Errorf("index error pane = %q, want error text", indexFailureText)
	}
	for _, absent := range []string{libraryGuideFullCount(published.BookCount), libraryGuidePromptFull, libraryGuidePromptCompact} {
		if strings.Contains(indexFailureText, absent) {
			t.Errorf("index error pane = %q, must not contain guide text %q", indexFailureText, absent)
		}
	}

	searchFailure := base
	searchFailure.Results.Err = errors.New("search failed")
	searchFailureText := strings.Join(drawClone("search error", &searchFailure, 60, 6), "\n")
	if !strings.Contains(searchFailureText, "search failed") {
		t.Errorf("search error pane = %q, want error text", searchFailureText)
	}
	for _, absent := range []string{libraryGuideFullCount(published.BookCount), libraryGuidePromptFull, libraryGuidePromptCompact} {
		if strings.Contains(searchFailureText, absent) {
			t.Errorf("search error pane = %q, must not contain guide text %q", searchFailureText, absent)
		}
	}

	populatedGroup := base
	populatedGroup.Group = &LibraryGroupView{Name: "Author", Scope: library.BookScopeAuthor}
	populatedGroup.Results = LibrarySearchResult{
		Books: []library.Entry{{
			ID:       library.EntryID{Source: "stub", Key: "group.fb2"},
			Metadata: book.Metadata{Title: "Grouped Book"},
		}},
		Total: 1,
	}
	populatedGroupText := strings.Join(drawClone("populated group", &populatedGroup, 60, 8), "\n")
	if !strings.Contains(populatedGroupText, "Grouped Book") {
		t.Errorf("populated unfiltered group pane = %q, want book row", populatedGroupText)
	}
	for _, absent := range []string{libraryGuideFullCount(published.BookCount), libraryGuidePromptFull, "No results"} {
		if strings.Contains(populatedGroupText, absent) {
			t.Errorf("populated unfiltered group pane = %q, must not contain %q", populatedGroupText, absent)
		}
	}

	emptyGroup := base
	emptyGroup.Group = &LibraryGroupView{Name: "Series", Scope: library.BookScopeSeries}
	emptyGroupText := strings.Join(drawClone("empty group", &emptyGroup, 60, 8), "\n")
	if !strings.Contains(emptyGroupText, "No results") {
		t.Errorf("empty unfiltered group pane = %q, want No results", emptyGroupText)
	}
	for _, absent := range []string{libraryGuideFullCount(published.BookCount), libraryGuidePromptFull, libraryGuidePromptCompact} {
		if strings.Contains(emptyGroupText, absent) {
			t.Errorf("empty unfiltered group pane = %q, must not contain guide text %q", emptyGroupText, absent)
		}
	}

	for _, list := range []struct {
		mode LibrarySearchMode
		name string
	}{
		{LibrarySearchAuthors, "Author List"},
		{LibrarySearchSeries, "Series List"},
	} {
		namesScreen := base
		namesScreen.Mode = list.mode
		namesScreen.Results = LibrarySearchResult{Names: []string{list.name}}
		namesText := strings.Join(drawClone(list.name, &namesScreen, 60, 8), "\n")
		if !strings.Contains(namesText, list.name) {
			t.Errorf("%s pane = %q, want ordinary name list", list.name, namesText)
		}
		for _, absent := range []string{libraryGuideFullCount(published.BookCount), libraryGuidePromptFull, libraryGuidePromptCompact} {
			if strings.Contains(namesText, absent) {
				t.Errorf("%s pane = %q, must not contain guide text %q", list.name, namesText, absent)
			}
		}
	}

	for _, status := range []library.IndexStatus{
		{},
		{Indexed: false, BookCount: 42},
	} {
		unindexed := base
		unindexed.IndexStatus = status
		unindexed.Results = LibrarySearchResult{}
		unindexed.Query = ""
		lines := drawClone("unindexed", &unindexed, 60, 10)
		for row, line := range lines {
			if strings.TrimSpace(line) != "" {
				t.Errorf("unindexed %+v row %d = %q, want blank pane without count", status, row, line)
			}
		}
		text := strings.Join(lines, "\n")
		for _, absent := range []string{"42", "books in this library", libraryGuidePromptFull, libraryGuidePromptCompact} {
			if strings.Contains(text, absent) {
				t.Errorf("unindexed %+v pane = %q, must not contain %q", status, text, absent)
			}
		}
	}

	resizeScreen := base
	resizeScreen.Selection = OpenList{Selected: 1, Top: 2}
	resizeScreen.ResultsFocused = true
	resizeResults := resizeScreen.Results
	resizeMode := resizeScreen.Mode
	resizeQuery := resizeScreen.Query
	resizeStatus := resizeScreen.IndexStatus
	resizeLog := log.list()
	g.Cursor = true
	beforeResizeCalls := statusCalls
	for _, dims := range []struct {
		label         string
		columns, rows int
	}{
		{"resize 60x10", 60, 10},
		{"resize 43x11", 43, 11},
		{"resize 80x12", 80, 12},
	} {
		lines := drawLibraryResultsLines(t, g, theme, &resizeScreen, dims.columns, dims.rows)
		assertLibraryGuideRows(t, dims.label, lines, dims.columns, dims.rows, published.BookCount)
	}
	if statusCalls != beforeResizeCalls {
		t.Errorf("resize queried source status %d -> %d", beforeResizeCalls, statusCalls)
	}
	if !g.Cursor {
		t.Error("drawing the guide changed GUI cursor focus")
	}
	if resizeScreen.Selection != (OpenList{Selected: 1, Top: 2}) {
		t.Errorf("guide changed selection = %+v, want selected 1 top 2", resizeScreen.Selection)
	}
	if !resizeScreen.ResultsFocused {
		t.Error("guide changed results focus")
	}
	if resizeScreen.Mode != resizeMode || resizeScreen.Query != resizeQuery ||
		resizeScreen.IndexStatus != resizeStatus ||
		!reflect.DeepEqual(resizeScreen.Results, resizeResults) {
		t.Errorf("guide changed screen state: mode=%v query=%q status=%+v results=%+v",
			resizeScreen.Mode, resizeScreen.Query, resizeScreen.IndexStatus, resizeScreen.Results)
	}
	if got := log.list(); !reflect.DeepEqual(got, resizeLog) {
		t.Errorf("guide resized source calls = %q, want %q", got, resizeLog)
	}
}

func TestLibrarySearchGuideLayout(t *testing.T) {
	type layoutCase struct {
		name          string
		columns, rows int
		bookCount     int
		text          []string
		check         func(t *testing.T, lines []string, columns, rows int)
	}
	allHints := append([]string(nil), libraryGuideHints...)
	cases := []layoutCase{
		{
			name: "even columns odd rows", columns: 80, rows: 13, bookCount: 124,
			text: append([]string{"124 books in this library", libraryGuidePromptFull}, allHints...),
		},
		{
			name: "odd columns even rows", columns: 81, rows: 12, bookCount: 1,
			text: append([]string{"1 book in this library", libraryGuidePromptFull}, allHints...),
		},
		{
			name: "odd columns odd rows", columns: 79, rows: 11, bookCount: 1000,
			text: append([]string{"1000 books in this library", libraryGuidePromptFull}, allHints...),
		},
		{
			name: "even columns even rows", columns: 60, rows: 10, bookCount: 0,
			text: append([]string{"0 books in this library", libraryGuidePromptFull}, allHints...),
		},
		{
			name: "constrained height two", columns: 80, rows: 2, bookCount: 124,
			text: []string{"124 books in this library", libraryGuidePromptFull},
		},
		{
			name: "constrained height one", columns: 80, rows: 1, bookCount: 124,
			text: []string{libraryGuidePromptFull},
		},
		{
			name: "constrained height five keeps first hints", columns: 80, rows: 5, bookCount: 124,
			text: []string{"124 books in this library", libraryGuidePromptFull, libraryGuideHints[0], libraryGuideHints[1], libraryGuideHints[2]},
			check: func(t *testing.T, lines []string, columns, rows int) {
				t.Helper()
				text := strings.Join(lines, "\n")
				for _, absent := range libraryGuideHints[3:] {
					if strings.Contains(text, absent) {
						t.Errorf("5-row guide contains omitted hint %q: %q", absent, text)
					}
				}
			},
		},
		{
			name: "constrained height eight omits separator", columns: 80, rows: 8, bookCount: 124,
			text: append([]string{"124 books in this library", libraryGuidePromptFull}, allHints...),
			check: func(t *testing.T, lines []string, columns, rows int) {
				t.Helper()
				for row := 0; row < rows; row++ {
					if row >= len(lines) {
						t.Errorf("8-row guide missing row %d", row)
						continue
					}
					if strings.TrimSpace(lines[row]) == "" {
						t.Errorf("8-row guide row %d = %q, want no blank separator without room for it", row, lines[row])
					}
				}
			},
		},
		{
			name: "constrained width filters hints", columns: 31, rows: 5, bookCount: 124,
			text: []string{"124 books in this library", libraryGuidePromptCompact, libraryGuideHints[1], libraryGuideHints[3]},
			check: func(t *testing.T, lines []string, columns, rows int) {
				t.Helper()
				if len(lines) <= 2 || strings.TrimSpace(lines[2]) != "" {
					got := "<missing>"
					if len(lines) > 2 {
						got = lines[2]
					}
					t.Errorf("31-column guide blank separator row = %q, want blank", got)
				}
				text := strings.Join(lines, "\n")
				for _, absent := range []string{"Tab / Shift", "Enter: Open", "/: Return", "s: Sort"} {
					if strings.Contains(text, absent) {
						t.Errorf("31-column guide contains partial or omitted hint %q: %q", absent, text)
					}
				}
			},
		},
		{
			name: "constrained width compact count and prompt", columns: 24, rows: 4, bookCount: 124,
			text: []string{"124 books", libraryGuidePromptCompact, libraryGuideHints[3]},
			check: func(t *testing.T, lines []string, columns, rows int) {
				t.Helper()
				if len(lines) <= 2 || strings.TrimSpace(lines[2]) != "" {
					got := "<missing>"
					if len(lines) > 2 {
						got = lines[2]
					}
					t.Errorf("24-column guide blank separator row = %q, want blank", got)
				}
				text := strings.Join(lines, "\n")
				for _, absent := range []string{"124 books in this library", libraryGuidePromptFull, "Tab / Shift", "Up / Down", "Enter: Open", "/: Return", "s: Sort"} {
					if strings.Contains(text, absent) {
						t.Errorf("24-column guide contains %q: %q", absent, text)
					}
				}
			},
		},
		{
			name: "narrow width digits and clipped prompt", columns: 8, rows: 2, bookCount: 124,
			text: []string{"124", "Type abo"},
			check: func(t *testing.T, lines []string, columns, rows int) {
				t.Helper()
				text := strings.Join(lines, "\n")
				for _, absent := range []string{"124 books", libraryGuidePromptCompact, "Esc:"} {
					if strings.Contains(text, absent) {
						t.Errorf("8-column guide contains %q: %q", absent, text)
					}
				}
			},
		},
		{
			name: "tiny width omits count instead of truncating", columns: 2, rows: 2, bookCount: 124,
			text: []string{"Ty"},
			check: func(t *testing.T, lines []string, columns, rows int) {
				t.Helper()
				text := strings.Join(lines, "\n")
				for _, absent := range []string{"12", "124", "books", libraryGuidePromptCompact, "Esc:"} {
					if strings.Contains(text, absent) {
						t.Errorf("2-column guide contains %q: %q", absent, text)
					}
				}
			},
		},
		{
			name: "minimum ten by two compact count", columns: 10, rows: 2, bookCount: 124,
			text: []string{"124 books", libraryGuidePromptCompact},
			check: func(t *testing.T, lines []string, columns, rows int) {
				t.Helper()
				text := strings.Join(lines, "\n")
				if strings.Contains(text, "Esc:") || strings.Contains(text, "Tab /") {
					t.Errorf("10x2 guide contains partial shortcut: %q", text)
				}
			},
		},
		{
			name: "minimum ten by two digits count", columns: 10, rows: 2, bookCount: 123456,
			text: []string{"123456", libraryGuidePromptCompact},
			check: func(t *testing.T, lines []string, columns, rows int) {
				t.Helper()
				text := strings.Join(lines, "\n")
				for _, absent := range []string{"12345 books", "123456 books", "Esc:", "Tab /", "Type in"} {
					if strings.Contains(text, absent) {
						t.Errorf("10x2 digits guide contains %q: %q", absent, text)
					}
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			view := newLibraryGuideView(t, tc.columns, tc.rows)
			DrawLibrarySearchGuide(view, tc.columns, tc.rows, tc.bookCount)
			lines := view.BufferLines()
			assertLibraryGuideRows(t, tc.name, lines, tc.columns, tc.rows, tc.bookCount)
			if got := libraryGuideTextRows(lines); !reflect.DeepEqual(got, tc.text) {
				t.Errorf("%s: visible guide rows = %q, want %q", tc.name, got, tc.text)
			}
			if view.FgColor != 17 || view.BgColor != 23 {
				t.Errorf("%s: guide changed view colors to fg=%d bg=%d, want 17/23", tc.name, view.FgColor, view.BgColor)
			}
			if tc.check != nil {
				tc.check(t, lines, tc.columns, tc.rows)
			}
		})
	}

	for _, dims := range []struct {
		name          string
		columns, rows int
	}{
		{"zero columns", 0, 5},
		{"zero rows", 20, 0},
		{"negative columns", -3, 5},
		{"negative rows", 20, -1},
	} {
		t.Run(dims.name, func(t *testing.T) {
			view := newLibraryGuideView(t, 20, 5)
			DrawLibrarySearchGuide(view, dims.columns, dims.rows, 124)
			if lines := view.BufferLines(); len(lines) != 0 {
				t.Errorf("%s: wrote %q, want nothing", dims.name, strings.Join(lines, "\n"))
			}
		})
	}
}

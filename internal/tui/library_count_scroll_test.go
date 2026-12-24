package tui

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"ader/internal/book"
	"ader/internal/library"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
)

func libraryCountTestBooks(count int) []library.Entry {
	books := make([]library.Entry, count)
	for i := 0; i < count; i++ {
		books[i] = library.Entry{
			ID: library.EntryID{Source: "stub", Key: fmt.Sprintf("book-%03d.fb2", i)},
			Metadata: book.Metadata{
				Title:   fmt.Sprintf("Book %03d", i),
				Authors: []string{fmt.Sprintf("Author %03d", i)},
			},
		}
	}
	return books
}

func libraryCountTestNames(count int) []string {
	names := make([]string, count)
	for i := 0; i < count; i++ {
		names[i] = fmt.Sprintf("Name %03d", i)
	}
	return names
}

func renderLibraryCountPaneView(t *testing.T, screen *LibrarySearchPresenter, columns, rows int) (string, *gocui.Gui) {
	t.Helper()
	g := newLibraryScreenGUI(t)
	libraryCountSetOutputMode(t, g, gocui.Output256)
	theme := libraryLoadingTheme()
	if err := DrawLibraryResultsPane(g, theme, screen, 2, 2, columns+2, rows+2); err != nil {
		t.Fatalf("draw results pane interior %dx%d: %v", columns, rows, err)
	}
	frame, err := g.View(LibraryResultsView + "-frame")
	if err != nil {
		t.Fatalf("results frame view: %v", err)
	}
	return libraryFormRow(frame, 0), g
}

func renderLibraryCountPane(t *testing.T, screen *LibrarySearchPresenter, columns, rows int) (string, []string) {
	t.Helper()
	title, g := renderLibraryCountPaneView(t, screen, columns, rows)
	view, err := g.View(LibraryResultsView)
	if err != nil {
		t.Fatalf("results view: %v", err)
	}
	return title, view.BufferLines()
}

// libraryCountSetOutputMode mirrors gocui.NewGui's Output256 setup without
// opening a terminal, so the view parses the production SGR color escapes.
func libraryCountSetOutputMode(t *testing.T, g *gocui.Gui, mode gocui.OutputMode) {
	t.Helper()
	field, ok := reflect.TypeOf(*g).FieldByName("outputMode")
	if !ok || field.Type != reflect.TypeOf(mode) {
		t.Fatal("gocui.Gui outputMode field is unavailable")
	}
	*(*gocui.OutputMode)(unsafe.Add(unsafe.Pointer(g), field.Offset)) = mode
}

func libraryCountVisibleRunes(line string) []rune {
	var visible strings.Builder
	for i := 0; i < len(line); {
		if line[i] == '\x1b' && i+1 < len(line) && line[i+1] == '[' {
			j := i + 2
			for j < len(line) && line[j] != 'm' {
				j++
			}
			if j < len(line) {
				i = j + 1
				continue
			}
		}
		visible.WriteByte(line[i])
		i++
	}
	return []rune(visible.String())
}

func libraryScrollbarColumn(text string) string {
	var column strings.Builder
	for _, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		runes := libraryCountVisibleRunes(line)
		if len(runes) == 0 {
			column.WriteRune(' ')
			continue
		}
		column.WriteRune(runes[len(runes)-1])
	}
	value := column.String()
	if !strings.ContainsAny(value, "░▓") {
		return ""
	}
	return value
}

func libraryCountExpectedScrollbar(rows, top, count int) []string {
	if rows <= 0 || count <= rows {
		return nil
	}
	thumbHeight := max(1, rows*rows/count)
	maxTop := count - rows
	thumbTop := 0
	if maxTop > 0 {
		thumbTop = top * (rows - thumbHeight) / maxTop
	}
	bar := make([]string, rows)
	for row := 0; row < rows; row++ {
		if row >= thumbTop && row < thumbTop+thumbHeight {
			bar[row] = "▓"
		} else {
			bar[row] = "░"
		}
	}
	return bar
}

func libraryCountTileExpectedScrollbar(rows, top, count int) string {
	bar := libraryCountExpectedScrollbar(rows, top, count)
	if bar == nil {
		return ""
	}
	return strings.Join(bar, "")
}

func libraryCountRenderedScrollbar(t *testing.T, g *gocui.Gui, columns, rows int) string {
	t.Helper()
	view, err := g.View(LibraryResultsView)
	if err != nil {
		t.Fatal(err)
	}
	for row, line := range view.BufferLines() {
		if strings.ContainsAny(line, "░▓") {
			t.Errorf("result row %d contains a scrollbar: %q", row, line)
		}
	}
	frame, err := g.View(LibraryResultsView + "-frame")
	if err != nil {
		t.Fatal(err)
	}
	var bar strings.Builder
	for row := 0; row < rows; row++ {
		runes := []rune(libraryFormRow(frame, row+1))
		if len(runes) != columns+2 {
			t.Fatalf("frame row %d has %d cells, want %d", row, len(runes), columns+2)
		}
		bar.WriteRune(runes[columns+1])
	}
	return bar.String()
}

func TestTC03_LibraryResultCountTitles(t *testing.T) {
	books := func(count int) []library.Entry { return libraryCountTestBooks(count) }
	textCases := []struct {
		name   string
		screen *LibrarySearchPresenter
		want   string
		base   string
	}{
		{
			name:   "twelve books all",
			screen: &LibrarySearchPresenter{Mode: LibrarySearchAll, Results: LibrarySearchResult{Books: books(12), Total: 12}},
			want:   "[Books] 12",
			base:   "[Books]",
		},
		{
			name:   "twelve books title",
			screen: &LibrarySearchPresenter{Mode: LibrarySearchTitles, Results: LibrarySearchResult{Books: books(12), Total: 12}},
			want:   "[Books] 12",
			base:   "[Books]",
		},
		{
			name:   "five hundred books",
			screen: &LibrarySearchPresenter{Mode: LibrarySearchAll, Results: LibrarySearchResult{Books: books(library.SearchResultLimit), Total: 500}},
			want:   "[Books] 500",
			base:   "[Books]",
		},
		{
			name:   "capped 502 books",
			screen: &LibrarySearchPresenter{Mode: LibrarySearchAll, Results: LibrarySearchResult{Books: books(library.SearchResultLimit), Total: 502}},
			want:   "[Books] 502 · 500 shown",
			base:   "[Books]",
		},
		{
			name: "group with 503 books",
			screen: &LibrarySearchPresenter{
				Mode:    LibrarySearchAuthors,
				Group:   &LibraryGroupView{Name: "Group"},
				Results: LibrarySearchResult{Books: books(503), Total: 503},
			},
			want: "[Books: Group] 503",
			base: "[Books: Group]",
		},
		{
			name:   "authors 499 names",
			screen: &LibrarySearchPresenter{Mode: LibrarySearchAuthors, Results: LibrarySearchResult{Names: libraryCountTestNames(499)}},
			want:   "[Authors]",
			base:   "[Authors]",
		},
		{
			name:   "authors 500 names",
			screen: &LibrarySearchPresenter{Mode: LibrarySearchAuthors, Results: LibrarySearchResult{Names: libraryCountTestNames(500)}},
			want:   "[Authors] Limit: 500",
			base:   "[Authors]",
		},
		{
			name:   "series 499 names",
			screen: &LibrarySearchPresenter{Mode: LibrarySearchSeries, Results: LibrarySearchResult{Names: libraryCountTestNames(499)}},
			want:   "[Series]",
			base:   "[Series]",
		},
		{
			name:   "series 500 names",
			screen: &LibrarySearchPresenter{Mode: LibrarySearchSeries, Results: LibrarySearchResult{Names: libraryCountTestNames(500)}},
			want:   "[Series] Limit: 500",
			base:   "[Series]",
		},
		{
			name:   "zero book results",
			screen: &LibrarySearchPresenter{Mode: LibrarySearchAll, Results: LibrarySearchResult{}},
			want:   "[Books]",
			base:   "[Books]",
		},
	}
	for _, tc := range textCases {
		t.Run(tc.name, func(t *testing.T) {
			const roomy = 200
			if got := LibraryResultsTitle(tc.screen, roomy); got != tc.want {
				t.Errorf("title at roomy width = %q, want %q", got, tc.want)
			}
			fullCells := runewidth.StringWidth(tc.want)
			if got := LibraryResultsTitle(tc.screen, fullCells); got != tc.want {
				t.Errorf("title at exact fit %d cells = %q, want %q", fullCells, got, tc.want)
			}
			if tc.want != tc.base {
				if got := LibraryResultsTitle(tc.screen, fullCells-1); got != tc.base {
					t.Errorf("title one cell too narrow = %q, want %q with count or notice omitted", got, tc.base)
				}
			}
		})
	}

	warning := library.IndexStatus{SkippedINPXFiles: 1, SkippedINPXRows: 2}
	inlineSuffix := " INPX: 1 files, 2 rows skipped"
	warningCases := []struct {
		name   string
		screen *LibrarySearchPresenter
		want   string
		base   string
	}{
		{
			name: "book twelve warning",
			screen: &LibrarySearchPresenter{
				Mode:    LibrarySearchAll,
				Results: LibrarySearchResult{Books: books(12), Total: 12, Status: warning},
			},
			want: "[!] [Books] 12" + inlineSuffix,
			base: "[!] [Books]" + inlineSuffix,
		},
		{
			name: "capped 502 warning",
			screen: &LibrarySearchPresenter{
				Mode:    LibrarySearchAll,
				Results: LibrarySearchResult{Books: books(library.SearchResultLimit), Total: 502, Status: warning},
			},
			want: "[!] [Books] 502 · 500 shown" + inlineSuffix,
			base: "[!] [Books]" + inlineSuffix,
		},
		{
			name: "group 503 warning",
			screen: &LibrarySearchPresenter{
				Mode:    LibrarySearchSeries,
				Group:   &LibraryGroupView{Name: "Group"},
				Results: LibrarySearchResult{Books: books(503), Total: 503, Status: warning},
			},
			want: "[!] [Books: Group] 503" + inlineSuffix,
			base: "[!] [Books: Group]" + inlineSuffix,
		},
		{
			name: "names 500 warning",
			screen: &LibrarySearchPresenter{
				Mode:    LibrarySearchAuthors,
				Results: LibrarySearchResult{Names: libraryCountTestNames(500), Status: warning},
			},
			want: "[!] [Authors] Limit: 500" + inlineSuffix,
			base: "[!] [Authors]" + inlineSuffix,
		},
	}
	for _, tc := range warningCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := LibraryResultsTitle(tc.screen, 200); got != tc.want {
				t.Errorf("warned title = %q, want %q", got, tc.want)
			}
			fullCells := runewidth.StringWidth(tc.want)
			if got := LibraryResultsTitle(tc.screen, fullCells); got != tc.want {
				t.Errorf("warned title at exact fit = %q, want %q", got, tc.want)
			}
			got := LibraryResultsTitle(tc.screen, fullCells-1)
			if got != tc.base {
				t.Errorf("warned title one cell too narrow = %q, want %q with prefix and suffix preserved", got, tc.base)
			}
			if strings.Contains(got, "502") || strings.Contains(got, "500 shown") || strings.Contains(got, "Limit:") {
				t.Errorf("warned narrow title = %q leaked partial count or notice", got)
			}
		})
	}

	t.Run("rendered roomy and narrow titles", func(t *testing.T) {
		screen := &LibrarySearchPresenter{
			Mode:    LibrarySearchAll,
			Results: LibrarySearchResult{Books: books(library.SearchResultLimit), Total: 502, Status: warning},
		}
		want := "[!] [Books] 502 · 500 shown" + inlineSuffix
		wantCells := runewidth.StringWidth(want)
		paddedWant := PaneCells(want)
		top, _ := renderLibraryCountPane(t, screen, wantCells, 4)
		if !strings.HasPrefix(top, "╭"+paddedWant) {
			t.Errorf("roomy results frame top = %q, want title %q", top, paddedWant)
		}
		base := "[!] [Books]" + inlineSuffix
		paddedBase := PaneCells(base)
		top, _ = renderLibraryCountPane(t, screen, wantCells-1, 4)
		if !strings.HasPrefix(top, "╭"+paddedBase) {
			t.Errorf("narrow results frame top = %q, want %q with count omitted", top, paddedBase)
		}
		if strings.Contains(top, "502") || strings.Contains(top, "shown") {
			t.Errorf("narrow results frame top = %q showed a partial count", top)
		}
	})
}

func TestTC04_LibraryResultScrollbar(t *testing.T) {
	t.Run("geometry", func(t *testing.T) {
		fitCases := []struct{ rows, top, count int }{
			{rows: 0, top: 0, count: 20},
			{rows: 1, top: 0, count: 1},
			{rows: 5, top: 0, count: 1},
			{rows: 5, top: 0, count: 5},
			{rows: 20, top: 10, count: 20},
			{rows: 500, top: 0, count: 500},
		}
		for _, tc := range fitCases {
			got := DrawLibraryResultsScrollbar(tc.rows, tc.top, tc.count)
			if len(got) > tc.rows {
				t.Errorf("drawLibraryResultsScrollbar(%d,%d,%d) returned %d cells, want at most %d",
					tc.rows, tc.top, tc.count, len(got), tc.rows)
			}
			for row, cell := range got {
				if cell != "" {
					t.Errorf("fitting list scrollbar row %d = %q, want empty", row, cell)
				}
			}
		}
		scrollCases := []struct{ rows, top, count int }{
			{rows: 5, top: 0, count: 6},
			{rows: 5, top: 1, count: 6},
			{rows: 5, top: 0, count: 20},
			{rows: 5, top: 7, count: 20},
			{rows: 5, top: 15, count: 20},
			{rows: 10, top: 0, count: 20},
			{rows: 10, top: 5, count: 20},
			{rows: 10, top: 10, count: 20},
			{rows: 10, top: 0, count: 500},
			{rows: 10, top: 245, count: 500},
			{rows: 10, top: 490, count: 500},
			{rows: 20, top: 0, count: 500},
			{rows: 20, top: 240, count: 500},
			{rows: 20, top: 480, count: 500},
		}
		for _, tc := range scrollCases {
			got := DrawLibraryResultsScrollbar(tc.rows, tc.top, tc.count)
			want := libraryCountExpectedScrollbar(tc.rows, tc.top, tc.count)
			if !slices.Equal(got, want) {
				t.Errorf("drawLibraryResultsScrollbar(%d,%d,%d) = %q, want %q",
					tc.rows, tc.top, tc.count, got, want)
				continue
			}
			if len(got) != tc.rows {
				t.Errorf("drawLibraryResultsScrollbar(%d,%d,%d) cells = %d, want %d",
					tc.rows, tc.top, tc.count, len(got), tc.rows)
			}
		}
	})

	t.Run("rendered lists", func(t *testing.T) {
		cases := []struct {
			name string
			rows int
			want string
		}{
			{name: "1 fits", rows: 4},
			{name: "1 non-fitting is still fitting", rows: 1},
			{name: "20 fits", rows: 20},
			{name: "20 scrolls", rows: 8},
			{name: "500 fits", rows: 500},
			{name: "500 scrolls", rows: 10},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				count := 500
				switch {
				case strings.HasPrefix(tc.name, "1 "):
					count = 1
				case strings.HasPrefix(tc.name, "20 "):
					count = 20
				}
				screen := &LibrarySearchPresenter{
					Mode:    LibrarySearchAll,
					Results: LibrarySearchResult{Books: libraryCountTestBooks(count), Total: count},
				}
				const columns = 32
				_, g := renderLibraryCountPaneView(t, screen, columns, tc.rows)
				if count <= tc.rows {
					if got := libraryCountRenderedScrollbar(t, g, columns, tc.rows); got != strings.Repeat("│", tc.rows) {
						t.Errorf("fitting list border = %q", got)
					}
					return
				}
				got := libraryCountRenderedScrollbar(t, g, columns, tc.rows)
				want := libraryCountTileExpectedScrollbar(tc.rows, 0, count)
				if got != want {
					t.Errorf("rendered scrollbar = %q, want %q", got, want)
				}
			})
		}
	})

	t.Run("tracks computed top and preserves visible rows", func(t *testing.T) {
		const columns, rows = 32, 8
		screen := &LibrarySearchPresenter{
			Mode:      LibrarySearchAll,
			Results:   LibrarySearchResult{Books: libraryCountTestBooks(20), Total: 20},
			Selection: OpenList{Selected: 12, Top: 0},
		}
		_, g := renderLibraryCountPaneView(t, screen, columns, rows)
		got := libraryCountRenderedScrollbar(t, g, columns, rows)
		want := libraryCountTileExpectedScrollbar(rows, 5, 20)
		if got != want {
			t.Errorf("rendered scrollbar = %q, want %q for computed top 5", got, want)
		}
		if screen.Selection.Top != 5 {
			t.Errorf("selection top after draw = %d, want preserved computed origin 5", screen.Selection.Top)
		}
		view, err := g.View(LibraryResultsView)
		if err != nil {
			t.Fatal(err)
		}
		if len(view.BufferLines()) < rows {
			t.Fatalf("rendered %d rows, want %d visible rows", len(view.BufferLines()), rows)
		}
	})

	t.Run("applies to names and groups", func(t *testing.T) {
		const columns, rows = 32, 8
		for _, tc := range []struct {
			name   string
			screen *LibrarySearchPresenter
		}{
			{
				name:   "author names",
				screen: &LibrarySearchPresenter{Mode: LibrarySearchAuthors, Results: LibrarySearchResult{Names: libraryCountTestNames(20)}},
			},
			{
				name:   "series names",
				screen: &LibrarySearchPresenter{Mode: LibrarySearchSeries, Results: LibrarySearchResult{Names: libraryCountTestNames(20)}},
			},
			{
				name: "author group",
				screen: &LibrarySearchPresenter{
					Mode:    LibrarySearchAuthors,
					Group:   &LibraryGroupView{Name: "Group"},
					Results: LibrarySearchResult{Books: libraryCountTestBooks(20), Total: 20},
				},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, g := renderLibraryCountPaneView(t, tc.screen, columns, rows)
				got := libraryCountRenderedScrollbar(t, g, columns, rows)
				want := libraryCountTileExpectedScrollbar(rows, 0, 20)
				if got != want {
					t.Errorf("scrollbar = %q, want %q", got, want)
				}
			})
		}
		t.Run("group that fits", func(t *testing.T) {
			screen := &LibrarySearchPresenter{
				Mode:    LibrarySearchAuthors,
				Group:   &LibraryGroupView{Name: "Group"},
				Results: LibrarySearchResult{Books: libraryCountTestBooks(2), Total: 2},
			}
			_, g := renderLibraryCountPaneView(t, screen, 32, 8)
			if got := libraryCountRenderedScrollbar(t, g, 32, 8); got != strings.Repeat("│", 8) {
				t.Errorf("fitting group border = %q", got)
			}
		})
	})

	t.Run("absent while empty loading pending or errored", func(t *testing.T) {
		const columns, rows = 32, 8
		base := libraryCountTestBooks(20)
		cases := []struct {
			name   string
			screen *LibrarySearchPresenter
		}{
			{
				name:   "empty",
				screen: &LibrarySearchPresenter{Mode: LibrarySearchAll, Query: "x", Results: LibrarySearchResult{Books: []library.Entry{}}},
			},
			{
				name:   "blank status",
				screen: &LibrarySearchPresenter{Mode: LibrarySearchAll, Results: LibrarySearchResult{}},
			},
			{
				name: "loading",
				screen: &LibrarySearchPresenter{
					Mode:    LibrarySearchAll,
					Loading: &LibraryLoading{},
					Results: LibrarySearchResult{Books: base, Total: len(base)},
				},
			},
			{
				name: "pending",
				screen: &LibrarySearchPresenter{
					Mode:    LibrarySearchAll,
					Query:   "x",
					Pending: true,
					Results: LibrarySearchResult{Books: base, Total: len(base)},
				},
			},
			{
				name: "index error",
				screen: &LibrarySearchPresenter{
					Mode:     LibrarySearchAll,
					Query:    "x",
					IndexErr: errors.New("index failed"),
					Results:  LibrarySearchResult{Books: base, Total: len(base)},
				},
			},
			{
				name: "search error",
				screen: &LibrarySearchPresenter{
					Mode:    LibrarySearchAll,
					Query:   "x",
					Results: LibrarySearchResult{Books: base, Total: len(base), Err: errors.New("search failed")},
				},
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				_, g := renderLibraryCountPaneView(t, tc.screen, columns, rows)
				if got := libraryCountRenderedScrollbar(t, g, columns, rows); got != strings.Repeat("│", rows) {
					t.Errorf("%s border = %q", tc.name, got)
				}
			})
		}
	})

	t.Run("keeps clip width match highlights and selection", func(t *testing.T) {
		const columns, rows = 30, 8
		const contentWidth = columns - 2
		entries := libraryCountTestBooks(20)
		labels := make([]library.BookLabel, len(entries))
		for i := range labels {
			text := fmt.Sprintf("match highlight clipped book title %03d beyond the pane edge", i)
			start := strings.Index(text, "match")
			labels[i] = library.BookLabel{
				Text:    text,
				Matches: []library.MatchSpan{{Start: start, End: start + len("match")}},
			}
		}
		screen := &LibrarySearchPresenter{
			Mode:      LibrarySearchAll,
			Query:     "match",
			Results:   LibrarySearchResult{Books: entries, Total: len(entries), BookLabels: labels},
			Selection: OpenList{Selected: 0, Top: 0},
		}
		theme := libraryLoadingTheme()
		accent := libraryCountAttrIndex(theme.FocusColor)
		background := libraryCountAttrIndex(theme.FooterBackground)
		_, g := renderLibraryCountPaneView(t, screen, columns, rows)
		view, err := g.View(LibraryResultsView)
		if err != nil {
			t.Fatalf("results view: %v", err)
		}
		frame, err := g.View(LibraryResultsView + "-frame")
		if err != nil {
			t.Fatal(err)
		}
		frameRows := libraryCountViewStyledCells(t, frame)
		styledRows := libraryCountViewStyledCells(t, view)
		wantBar := []rune(libraryCountTileExpectedScrollbar(rows, 0, len(entries)))
		if len(wantBar) != rows {
			t.Fatalf("expected scrollbar has %d runes, want %d", len(wantBar), rows)
		}
		if len(styledRows) < rows {
			t.Fatalf("rendered %d rows, want %d", len(styledRows), rows)
		}
		for row := 0; row < rows; row++ {
			gotCells := styledRows[row]
			if len(gotCells) != columns-1 {
				t.Fatalf("row %d visible cells = %d, want %d", row, len(gotCells), columns-1)
			}
			scrollCell := frameRows[row+1][columns+1]
			if scrollCell.ch != wantBar[row] || scrollCell.fg != accent || scrollCell.bg != background || scrollCell.reverse {
				t.Errorf("row %d scrollbar cell = %+v, want %q in frame colors", row, scrollCell, wantBar[row])
			}

			selected := row == 0
			wantCells := libraryTestBookRowCells(t, labels[row], false, 0, contentWidth, selected, 0, theme)
			if len(wantCells) != columns-1 {
				t.Fatalf("expected row %d cells = %d, want %d", row, len(wantCells), columns-1)
			}
			for column := 0; column < columns-1; column++ {
				if gotCells[column] != wantCells[column] {
					t.Errorf("row %d column %d = %+v, want %+v", row, column, gotCells[column], wantCells[column])
				}
			}
			if selected {
				for column := 1; column < columns-1; column++ {
					if !gotCells[column].reverse {
						t.Errorf("selected row column %d lost reverse selection highlight", column)
					}
				}
				bodyStart := 1 + scrollTestPrefixWidth
				for column := bodyStart; column < bodyStart+len("match"); column++ {
					if gotCells[column].fg != accent {
						t.Errorf("selected match column %d foreground = %d, want accent %d", column, gotCells[column].fg, accent)
					}
				}
			}
		}
	})
}

type libraryCountStyledCell struct {
	ch      rune
	fg      int
	bg      int
	reverse bool
}

func libraryCountViewStyledCells(t *testing.T, view *gocui.View) [][]libraryCountStyledCell {
	t.Helper()
	lines := reflect.ValueOf(view).Elem().FieldByName("lines")
	if !lines.IsValid() || lines.Kind() != reflect.Slice {
		t.Fatalf("gocui view %s has no styled cell buffer", view.Name())
	}
	rows := make([][]libraryCountStyledCell, lines.Len())
	for row := 0; row < lines.Len(); row++ {
		line := lines.Index(row)
		if line.Kind() != reflect.Slice {
			t.Fatalf("gocui view %s row %d is not a cell slice", view.Name(), row)
		}
		rows[row] = make([]libraryCountStyledCell, line.Len())
		for column := 0; column < line.Len(); column++ {
			cell := line.Index(column)
			fgAttr := gocui.Attribute(libraryCountCellBits(t, cell, "fgColor"))
			bgAttr := gocui.Attribute(libraryCountCellBits(t, cell, "bgColor"))
			rows[row][column] = libraryCountStyledCell{
				ch:      rune(libraryCountCellBits(t, cell, "chr")),
				fg:      libraryCountColorIndex(fgAttr, view.FgColor),
				bg:      libraryCountColorIndex(bgAttr, view.BgColor),
				reverse: fgAttr&gocui.AttrReverse != 0,
			}
		}
	}
	return rows
}

func libraryCountCellBits(t *testing.T, cell reflect.Value, name string) uint64 {
	t.Helper()
	field := cell.FieldByName(name)
	if !field.IsValid() {
		t.Fatalf("gocui cell has no %s field", name)
	}
	switch field.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return uint64(field.Int())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return field.Uint()
	}
	t.Fatalf("gocui cell field %s has unexpected kind %v", name, field.Kind())
	return 0
}

func libraryCountColorIndex(attr, fallback gocui.Attribute) int {
	if attr == gocui.ColorDefault {
		attr = fallback
	}
	return libraryCountAttrIndex(attr)
}

func libraryCountAttrIndex(attr gocui.Attribute) int {
	color := attr & 0x1ff
	if color == gocui.ColorDefault {
		return -1
	}
	return int(color) - 1
}

func parseLibraryCountStyledLine(t *testing.T, line string, normal, background gocui.Attribute) []libraryCountStyledCell {
	t.Helper()
	var cells []libraryCountStyledCell
	resetFg := libraryCountAttrIndex(normal)
	resetBg := libraryCountAttrIndex(background)
	fg := resetFg
	bg := resetBg
	reverse := false
	runes := []rune(line)
	for i := 0; i < len(runes); {
		if runes[i] != '\x1b' {
			cells = append(cells, libraryCountStyledCell{ch: runes[i], fg: fg, bg: bg, reverse: reverse})
			i++
			continue
		}
		if i+1 >= len(runes) || runes[i+1] != '[' {
			t.Fatalf("unsupported escape in row %q", line)
		}
		end := i + 2
		for end < len(runes) && runes[end] != 'm' {
			end++
		}
		if end >= len(runes) {
			t.Fatalf("unterminated escape in row %q", line)
		}
		params := strings.Split(string(runes[i+2:end]), ";")
		for param := 0; param < len(params); {
			switch params[param] {
			case "", "0":
				fg = resetFg
				bg = resetBg
				reverse = false
				param++
			case "39":
				fg = resetFg
				param++
			case "49":
				bg = resetBg
				param++
			case "7":
				reverse = true
				param++
			case "27":
				reverse = false
				param++
			case "38", "48":
				if param+2 >= len(params) || params[param+1] != "5" {
					t.Fatalf("unsupported color escape %q in row %q", params, line)
				}
				var value int
				if _, err := fmt.Sscan(params[param+2], &value); err != nil {
					t.Fatalf("invalid color %q in row %q", params[param+2], line)
				}
				if params[param] == "38" {
					fg = value
				} else {
					bg = value
				}
				param += 3
			default:
				t.Fatalf("unexpected SGR parameter %q in row %q", params[param], line)
			}
		}
		i = end + 1
	}
	return cells
}

type libraryCountRequest struct {
	ctx   context.Context
	text  string
	scope library.BookScope
	order library.BookOrder
}

type libraryCountReply struct {
	books []library.Entry
	total int
	err   error
}

type libraryCountCanceledWorker struct {
	ctx       context.Context
	goroutine uint64
}

func libraryCountCurrentGoroutineID() uint64 {
	var buf [64]byte
	n := runtime.Stack(buf[:], false)
	header := strings.TrimPrefix(string(buf[:n]), "goroutine ")
	end := strings.IndexByte(header, ' ')
	if end < 0 {
		return 0
	}
	id, err := strconv.ParseUint(header[:end], 10, 64)
	if err != nil {
		return 0
	}
	return id
}

func libraryCountGoroutinePresent(id uint64) bool {
	size := 1 << 16
	buf := make([]byte, size)
	for {
		n := runtime.Stack(buf, true)
		if n < len(buf) {
			buf = buf[:n]
			break
		}
		size *= 2
		buf = make([]byte, size)
	}
	prefix := "goroutine " + strconv.FormatUint(id, 10) + " "
	for _, line := range strings.Split(string(buf), "\n") {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}

func libraryCountWaitGoroutineExit(t *testing.T, id uint64) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for libraryCountGoroutinePresent(id) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for canceled search worker goroutine %d to exit", id)
		}
		runtime.Gosched()
		time.Sleep(time.Millisecond)
	}
}

func TestTC05_LibraryResultStaleTotalAndCanceledReply(t *testing.T) {
	t.Run("stale async reply cannot overwrite active results", func(t *testing.T) {
		requests := make(chan libraryCountRequest, 4)
		replies := make(chan libraryCountReply, 4)
		source := libraryScreenSourceStub{
			findBooks: func(ctx context.Context, text string, scope library.BookScope, order library.BookOrder) ([]library.Entry, int, error) {
				requests <- libraryCountRequest{ctx: ctx, text: text, scope: scope, order: order}
				reply := <-replies
				if err := ctx.Err(); err != nil {
					return nil, 0, err
				}
				return reply.books, reply.total, reply.err
			},
			author: func(context.Context, string) ([]string, error) { return nil, nil },
			series: func(context.Context, string) ([]string, error) { return nil, nil },
			open: func(context.Context, library.EntryID) (*book.Book, book.Location, error) {
				return nil, book.Location{}, errors.New("unexpected open")
			},
		}
		callbacks := make(chan func(), 4)
		enqueue := func(apply func()) { callbacks <- apply }
		screen := &LibrarySearchPresenter{
			Source: source,
			Mode:   LibrarySearchAll,
			Query:  "old",
			Order:  library.BookOrderAuthor,
		}
		defer screen.CancelSearch()

		screen.RequestSearch(0, library.EntryID{}, enqueue)
		oldCall := receiveLibraryScreenEvent(t, requests)
		if oldCall.text != "old" || oldCall.scope != library.BookScopeAll || oldCall.order != library.BookOrderAuthor {
			t.Fatalf("old request = %+v, want all/old/author", oldCall)
		}
		oldBooks := libraryCountTestBooks(library.SearchResultLimit)
		replies <- libraryCountReply{books: oldBooks, total: 502}
		oldApply := receiveLibraryScreenEvent(t, callbacks)

		if !screen.Edit(0, 'x') || screen.Query != "oldx" {
			t.Fatalf("query edit left %q, want oldx", screen.Query)
		}
		screen.ApplySortOrder(library.BookOrderTitle, enqueue)
		newCall := receiveLibraryScreenEvent(t, requests)
		if newCall.text != "oldx" || newCall.scope != library.BookScopeAll || newCall.order != library.BookOrderTitle {
			t.Fatalf("new request = %+v, want all/oldx/title", newCall)
		}
		newBooks := libraryCountTestBooks(20)
		replies <- libraryCountReply{books: newBooks, total: len(newBooks)}
		newApply := receiveLibraryScreenEvent(t, callbacks)
		if !screen.Pending {
			t.Fatal("new result arrived without pending state")
		}
		newApply()
		if screen.Pending || screen.Results.Total != len(newBooks) ||
			!slices.Equal(entryKeysForTest(screen.Results.Books), entryKeysForTest(newBooks)) {
			t.Fatalf("new results = total %d len %d pending=%t, want total %d len %d",
				screen.Results.Total, len(screen.Results.Books), screen.Pending, len(newBooks), len(newBooks))
		}
		screen.Selection = OpenList{Selected: 12, Top: 5}
		beforeTitle, beforeGUI := renderLibraryCountPaneView(t, screen, 40, 8)
		if !strings.Contains(beforeTitle, "[Books] 20") || strings.Contains(beforeTitle, "502") {
			t.Fatalf("active title = %q, want [Books] 20 without stale total", beforeTitle)
		}
		if got, want := libraryCountRenderedScrollbar(t, beforeGUI, 40, 8), libraryCountTileExpectedScrollbar(8, 5, len(newBooks)); got != want {
			t.Fatalf("active scrollbar = %q, want %q", got, want)
		}

		oldApply()
		if screen.Query != "oldx" || screen.Order != library.BookOrderTitle ||
			screen.Pending || screen.Selection != (OpenList{Selected: 12, Top: 5}) ||
			screen.Results.Total != len(newBooks) ||
			!slices.Equal(entryKeysForTest(screen.Results.Books), entryKeysForTest(newBooks)) {
			t.Fatalf("stale reply changed state: query=%q order=%d pending=%t selection=%+v total=%d books=%v",
				screen.Query, screen.Order, screen.Pending, screen.Selection,
				screen.Results.Total, entryKeysForTest(screen.Results.Books))
		}
		afterTitle, afterGUI := renderLibraryCountPaneView(t, screen, 40, 8)
		beforeView, err := beforeGUI.View(LibraryResultsView)
		if err != nil {
			t.Fatal(err)
		}
		afterView, err := afterGUI.View(LibraryResultsView)
		if err != nil {
			t.Fatal(err)
		}
		if afterTitle != beforeTitle || !slices.Equal(afterView.BufferLines(), beforeView.BufferLines()) ||
			libraryCountRenderedScrollbar(t, afterGUI, 40, 8) != libraryCountRenderedScrollbar(t, beforeGUI, 40, 8) {
			t.Fatalf("stale reply changed rendered title/scrollbar: title %q -> %q", beforeTitle, afterTitle)
		}
	})

	t.Run("canceled request result cannot overwrite active results", func(t *testing.T) {
		release := make(chan struct{})
		var releaseOnce sync.Once
		releaseOld := func() { releaseOnce.Do(func() { close(release) }) }
		t.Cleanup(releaseOld)
		oldCall := make(chan libraryCountCanceledWorker, 1)
		newBooks := libraryCountTestBooks(20)
		source := libraryScreenSourceStub{
			findBooks: func(ctx context.Context, text string, scope library.BookScope, order library.BookOrder) ([]library.Entry, int, error) {
				if text == "old" {
					oldCall <- libraryCountCanceledWorker{
						ctx:       ctx,
						goroutine: libraryCountCurrentGoroutineID(),
					}
					<-ctx.Done()
					<-release
					return libraryCountTestBooks(library.SearchResultLimit), 502, nil
				}
				if text != "oldx" {
					t.Errorf("unexpected FindBooks text %q", text)
					return nil, 0, nil
				}
				return newBooks, len(newBooks), nil
			},
			author: func(context.Context, string) ([]string, error) { return nil, nil },
			series: func(context.Context, string) ([]string, error) { return nil, nil },
			open: func(context.Context, library.EntryID) (*book.Book, book.Location, error) {
				return nil, book.Location{}, errors.New("unexpected open")
			},
		}
		callbacks := make(chan func(), 4)
		enqueue := func(apply func()) { callbacks <- apply }
		screen := &LibrarySearchPresenter{
			Source: source,
			Mode:   LibrarySearchAll,
			Query:  "old",
			Order:  library.BookOrderTitle,
		}
		defer screen.CancelSearch()

		screen.RequestSearch(0, library.EntryID{}, enqueue)
		oldRequest := receiveLibraryScreenEvent(t, oldCall)
		canceledCtx := oldRequest.ctx
		if oldRequest.goroutine == 0 {
			t.Fatal("could not determine canceled worker goroutine ID")
		}
		if !screen.Edit(0, 'x') || screen.Query != "oldx" {
			t.Fatalf("query edit left %q, want oldx", screen.Query)
		}
		if !errors.Is(canceledCtx.Err(), context.Canceled) {
			t.Fatalf("old context err = %v, want context.Canceled", canceledCtx.Err())
		}
		screen.RequestSearch(0, library.EntryID{}, enqueue)
		newApply := receiveLibraryScreenEvent(t, callbacks)
		newApply()
		if screen.Pending || screen.Results.Total != len(newBooks) ||
			!slices.Equal(entryKeysForTest(screen.Results.Books), entryKeysForTest(newBooks)) {
			t.Fatalf("new results = total %d len %d pending=%t, want %d books",
				screen.Results.Total, len(screen.Results.Books), screen.Pending, len(newBooks))
		}
		screen.Selection = OpenList{Selected: 12, Top: 5}
		beforeTitle, beforeLines := renderLibraryCountPane(t, screen, 40, 8)

		releaseOld()
		libraryCountWaitGoroutineExit(t, oldRequest.goroutine)
		for drained := false; !drained; {
			select {
			case apply := <-callbacks:
				if apply != nil {
					apply()
				}
			default:
				drained = true
			}
		}
		if screen.Query != "oldx" || screen.Order != library.BookOrderTitle ||
			screen.Pending || screen.Selection != (OpenList{Selected: 12, Top: 5}) ||
			screen.Results.Total != len(newBooks) ||
			!slices.Equal(entryKeysForTest(screen.Results.Books), entryKeysForTest(newBooks)) {
			t.Fatalf("canceled result changed state: query=%q order=%d pending=%t selection=%+v total=%d books=%v",
				screen.Query, screen.Order, screen.Pending, screen.Selection,
				screen.Results.Total, entryKeysForTest(screen.Results.Books))
		}
		afterTitle, afterLines := renderLibraryCountPane(t, screen, 40, 8)
		if afterTitle != beforeTitle || !slices.Equal(afterLines, beforeLines) {
			t.Fatalf("canceled result changed rendered title/scrollbar: title %q -> %q", beforeTitle, afterTitle)
		}
	})
}

func entryKeysForTest(entries []library.Entry) []string {
	keys := make([]string, len(entries))
	for i, entry := range entries {
		keys[i] = entry.ID.Key
	}
	return keys
}

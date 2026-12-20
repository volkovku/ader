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

func renderLibraryCountPaneView(t *testing.T, screen *libraryScreen, columns, rows int) (string, *gocui.Gui) {
	t.Helper()
	g := newLibraryScreenGUI(t)
	libraryCountSetOutputMode(t, g, gocui.Output256)
	theme := libraryLoadingTheme()
	if err := drawLibraryResultsPane(g, theme, screen, 2, 2, columns+2, rows+2); err != nil {
		t.Fatalf("draw results pane interior %dx%d: %v", columns, rows, err)
	}
	frame, err := g.View(libraryResultsView + "-frame")
	if err != nil {
		t.Fatalf("results frame view: %v", err)
	}
	return libraryFormRow(frame, 0), g
}

func renderLibraryCountPane(t *testing.T, screen *libraryScreen, columns, rows int) (string, []string) {
	t.Helper()
	title, g := renderLibraryCountPaneView(t, screen, columns, rows)
	view, err := g.View(libraryResultsView)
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

func libraryCountRenderedScrollbar(t *testing.T, lines []string, columns, rows int) string {
	t.Helper()
	if len(lines) < rows {
		t.Fatalf("rendered %d lines, want at least %d", len(lines), rows)
	}
	var bar strings.Builder
	for row := 0; row < rows; row++ {
		runes := libraryCountVisibleRunes(lines[row])
		if len(runes) != columns {
			t.Fatalf("row %d visible cells = %d (%q), want %d", row, len(runes), string(runes), columns)
		}
		bar.WriteRune(runes[columns-1])
	}
	return bar.String()
}

func libraryCountAssertNoScrollbar(t *testing.T, lines []string, rows int, label string) {
	t.Helper()
	for row, line := range lines {
		if row >= rows {
			break
		}
		if strings.ContainsAny(line, "░▓") {
			t.Errorf("%s: row %d = %q unexpectedly contains scrollbar glyph", label, row, line)
		}
	}
}

func TestTC03_LibraryResultCountTitles(t *testing.T) {
	books := func(count int) []library.Entry { return libraryCountTestBooks(count) }
	textCases := []struct {
		name   string
		screen *libraryScreen
		want   string
		base   string
	}{
		{
			name:   "twelve books all",
			screen: &libraryScreen{mode: librarySearchAll, results: librarySearchResult{books: books(12), total: 12}},
			want:   "[Books] 12",
			base:   "[Books]",
		},
		{
			name:   "twelve books title",
			screen: &libraryScreen{mode: librarySearchTitles, results: librarySearchResult{books: books(12), total: 12}},
			want:   "[Books] 12",
			base:   "[Books]",
		},
		{
			name:   "five hundred books",
			screen: &libraryScreen{mode: librarySearchAll, results: librarySearchResult{books: books(library.SearchResultLimit), total: 500}},
			want:   "[Books] 500",
			base:   "[Books]",
		},
		{
			name:   "capped 502 books",
			screen: &libraryScreen{mode: librarySearchAll, results: librarySearchResult{books: books(library.SearchResultLimit), total: 502}},
			want:   "[Books] 502 · 500 shown",
			base:   "[Books]",
		},
		{
			name: "group with 503 books",
			screen: &libraryScreen{
				mode:    librarySearchAuthors,
				group:   &libraryGroupView{name: "Group"},
				results: librarySearchResult{books: books(503), total: 503},
			},
			want: "[Books: Group] 503",
			base: "[Books: Group]",
		},
		{
			name:   "authors 499 names",
			screen: &libraryScreen{mode: librarySearchAuthors, results: librarySearchResult{names: libraryCountTestNames(499)}},
			want:   "[Authors]",
			base:   "[Authors]",
		},
		{
			name:   "authors 500 names",
			screen: &libraryScreen{mode: librarySearchAuthors, results: librarySearchResult{names: libraryCountTestNames(500)}},
			want:   "[Authors] Limit: 500",
			base:   "[Authors]",
		},
		{
			name:   "series 499 names",
			screen: &libraryScreen{mode: librarySearchSeries, results: librarySearchResult{names: libraryCountTestNames(499)}},
			want:   "[Series]",
			base:   "[Series]",
		},
		{
			name:   "series 500 names",
			screen: &libraryScreen{mode: librarySearchSeries, results: librarySearchResult{names: libraryCountTestNames(500)}},
			want:   "[Series] Limit: 500",
			base:   "[Series]",
		},
		{
			name:   "zero book results",
			screen: &libraryScreen{mode: librarySearchAll, results: librarySearchResult{}},
			want:   "[Books]",
			base:   "[Books]",
		},
	}
	for _, tc := range textCases {
		t.Run(tc.name, func(t *testing.T) {
			const roomy = 200
			if got := libraryResultsTitle(tc.screen, roomy); got != tc.want {
				t.Errorf("title at roomy width = %q, want %q", got, tc.want)
			}
			fullCells := runewidth.StringWidth(tc.want)
			if got := libraryResultsTitle(tc.screen, fullCells); got != tc.want {
				t.Errorf("title at exact fit %d cells = %q, want %q", fullCells, got, tc.want)
			}
			if tc.want != tc.base {
				if got := libraryResultsTitle(tc.screen, fullCells-1); got != tc.base {
					t.Errorf("title one cell too narrow = %q, want %q with count or notice omitted", got, tc.base)
				}
			}
		})
	}

	warning := library.IndexStatus{SkippedINPXFiles: 1, SkippedINPXRows: 2}
	inlineSuffix := " INPX: 1 files, 2 rows skipped"
	warningCases := []struct {
		name   string
		screen *libraryScreen
		want   string
		base   string
	}{
		{
			name: "book twelve warning",
			screen: &libraryScreen{
				mode:    librarySearchAll,
				results: librarySearchResult{books: books(12), total: 12, status: warning},
			},
			want: "[!] [Books] 12" + inlineSuffix,
			base: "[!] [Books]" + inlineSuffix,
		},
		{
			name: "capped 502 warning",
			screen: &libraryScreen{
				mode:    librarySearchAll,
				results: librarySearchResult{books: books(library.SearchResultLimit), total: 502, status: warning},
			},
			want: "[!] [Books] 502 · 500 shown" + inlineSuffix,
			base: "[!] [Books]" + inlineSuffix,
		},
		{
			name: "group 503 warning",
			screen: &libraryScreen{
				mode:    librarySearchSeries,
				group:   &libraryGroupView{name: "Group"},
				results: librarySearchResult{books: books(503), total: 503, status: warning},
			},
			want: "[!] [Books: Group] 503" + inlineSuffix,
			base: "[!] [Books: Group]" + inlineSuffix,
		},
		{
			name: "names 500 warning",
			screen: &libraryScreen{
				mode:    librarySearchAuthors,
				results: librarySearchResult{names: libraryCountTestNames(500), status: warning},
			},
			want: "[!] [Authors] Limit: 500" + inlineSuffix,
			base: "[!] [Authors]" + inlineSuffix,
		},
	}
	for _, tc := range warningCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := libraryResultsTitle(tc.screen, 200); got != tc.want {
				t.Errorf("warned title = %q, want %q", got, tc.want)
			}
			fullCells := runewidth.StringWidth(tc.want)
			if got := libraryResultsTitle(tc.screen, fullCells); got != tc.want {
				t.Errorf("warned title at exact fit = %q, want %q", got, tc.want)
			}
			got := libraryResultsTitle(tc.screen, fullCells-1)
			if got != tc.base {
				t.Errorf("warned title one cell too narrow = %q, want %q with prefix and suffix preserved", got, tc.base)
			}
			if strings.Contains(got, "502") || strings.Contains(got, "500 shown") || strings.Contains(got, "Limit:") {
				t.Errorf("warned narrow title = %q leaked partial count or notice", got)
			}
		})
	}

	t.Run("rendered roomy and narrow titles", func(t *testing.T) {
		screen := &libraryScreen{
			mode:    librarySearchAll,
			results: librarySearchResult{books: books(library.SearchResultLimit), total: 502, status: warning},
		}
		want := "[!] [Books] 502 · 500 shown" + inlineSuffix
		wantCells := runewidth.StringWidth(want)
		paddedWant := paneCells(want)
		top, _ := renderLibraryCountPane(t, screen, wantCells, 4)
		if !strings.HasPrefix(top, "╭"+paddedWant) {
			t.Errorf("roomy results frame top = %q, want title %q", top, paddedWant)
		}
		base := "[!] [Books]" + inlineSuffix
		paddedBase := paneCells(base)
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
			got := drawLibraryResultsScrollbar(tc.rows, tc.top, tc.count)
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
			got := drawLibraryResultsScrollbar(tc.rows, tc.top, tc.count)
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
				screen := &libraryScreen{
					mode:    librarySearchAll,
					results: librarySearchResult{books: libraryCountTestBooks(count), total: count},
				}
				const columns = 32
				_, lines := renderLibraryCountPane(t, screen, columns, tc.rows)
				if count <= tc.rows {
					libraryCountAssertNoScrollbar(t, lines, tc.rows, tc.name)
					return
				}
				got := libraryCountRenderedScrollbar(t, lines, columns, tc.rows)
				want := libraryCountTileExpectedScrollbar(tc.rows, 0, count)
				if got != want {
					t.Errorf("rendered scrollbar = %q, want %q", got, want)
				}
			})
		}
	})

	t.Run("tracks computed top and preserves visible rows", func(t *testing.T) {
		const columns, rows = 32, 8
		screen := &libraryScreen{
			mode:      librarySearchAll,
			results:   librarySearchResult{books: libraryCountTestBooks(20), total: 20},
			selection: openList{selected: 12, top: 0},
		}
		_, lines := renderLibraryCountPane(t, screen, columns, rows)
		got := libraryCountRenderedScrollbar(t, lines, columns, rows)
		want := libraryCountTileExpectedScrollbar(rows, 5, 20)
		if got != want {
			t.Errorf("rendered scrollbar = %q, want %q for computed top 5", got, want)
		}
		if screen.selection.top != 5 {
			t.Errorf("selection top after draw = %d, want preserved computed origin 5", screen.selection.top)
		}
		if len(lines) < rows {
			t.Fatalf("rendered %d rows, want %d visible rows", len(lines), rows)
		}
	})

	t.Run("applies to names and groups", func(t *testing.T) {
		const columns, rows = 32, 8
		for _, tc := range []struct {
			name   string
			screen *libraryScreen
		}{
			{
				name:   "author names",
				screen: &libraryScreen{mode: librarySearchAuthors, results: librarySearchResult{names: libraryCountTestNames(20)}},
			},
			{
				name:   "series names",
				screen: &libraryScreen{mode: librarySearchSeries, results: librarySearchResult{names: libraryCountTestNames(20)}},
			},
			{
				name: "author group",
				screen: &libraryScreen{
					mode:    librarySearchAuthors,
					group:   &libraryGroupView{name: "Group"},
					results: librarySearchResult{books: libraryCountTestBooks(20), total: 20},
				},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, lines := renderLibraryCountPane(t, tc.screen, columns, rows)
				got := libraryCountRenderedScrollbar(t, lines, columns, rows)
				want := libraryCountTileExpectedScrollbar(rows, 0, 20)
				if got != want {
					t.Errorf("scrollbar = %q, want %q", got, want)
				}
			})
		}
		t.Run("group that fits", func(t *testing.T) {
			screen := &libraryScreen{
				mode:    librarySearchAuthors,
				group:   &libraryGroupView{name: "Group"},
				results: librarySearchResult{books: libraryCountTestBooks(2), total: 2},
			}
			_, lines := renderLibraryCountPane(t, screen, 32, 8)
			libraryCountAssertNoScrollbar(t, lines, 8, "fitting group")
		})
	})

	t.Run("absent while empty loading pending or errored", func(t *testing.T) {
		const columns, rows = 32, 8
		base := libraryCountTestBooks(20)
		cases := []struct {
			name   string
			screen *libraryScreen
		}{
			{
				name:   "empty",
				screen: &libraryScreen{mode: librarySearchAll, query: "x", results: librarySearchResult{books: []library.Entry{}}},
			},
			{
				name:   "blank status",
				screen: &libraryScreen{mode: librarySearchAll, results: librarySearchResult{}},
			},
			{
				name: "loading",
				screen: &libraryScreen{
					mode:    librarySearchAll,
					loading: &libraryLoading{},
					results: librarySearchResult{books: base, total: len(base)},
				},
			},
			{
				name: "pending",
				screen: &libraryScreen{
					mode:    librarySearchAll,
					query:   "x",
					pending: true,
					results: librarySearchResult{books: base, total: len(base)},
				},
			},
			{
				name: "index error",
				screen: &libraryScreen{
					mode:     librarySearchAll,
					query:    "x",
					indexErr: errors.New("index failed"),
					results:  librarySearchResult{books: base, total: len(base)},
				},
			},
			{
				name: "search error",
				screen: &libraryScreen{
					mode:    librarySearchAll,
					query:   "x",
					results: librarySearchResult{books: base, total: len(base), err: errors.New("search failed")},
				},
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				_, lines := renderLibraryCountPane(t, tc.screen, columns, rows)
				libraryCountAssertNoScrollbar(t, lines, rows, tc.name)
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
		screen := &libraryScreen{
			mode:      librarySearchAll,
			query:     "match",
			results:   librarySearchResult{books: entries, total: len(entries), bookLabels: labels},
			selection: openList{selected: 0, top: 0},
		}
		theme := libraryLoadingTheme()
		normal := libraryCountAttrIndex(theme.FooterText)
		accent := libraryCountAttrIndex(theme.FocusColor)
		background := libraryCountAttrIndex(theme.FooterBackground)
		_, g := renderLibraryCountPaneView(t, screen, columns, rows)
		view, err := g.View(libraryResultsView)
		if err != nil {
			t.Fatalf("results view: %v", err)
		}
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
			if len(gotCells) != columns {
				t.Fatalf("row %d visible cells = %d, want %d", row, len(gotCells), columns)
			}
			scrollCell := gotCells[columns-1]
			if scrollCell.ch != wantBar[row] {
				t.Errorf("row %d scrollbar cell = %q, want %q", row, scrollCell.ch, wantBar[row])
			}
			if scrollCell.fg == accent {
				t.Errorf("row %d scrollbar uses match accent foreground", row)
			}
			if scrollCell.fg != normal {
				t.Errorf("row %d scrollbar foreground = %d, want pane normal %d", row, scrollCell.fg, normal)
			}
			if scrollCell.bg != background {
				t.Errorf("row %d scrollbar background = %d, want pane normal %d", row, scrollCell.bg, background)
			}
			if scrollCell.reverse {
				t.Errorf("row %d scrollbar unexpectedly reverse-highlighted", row)
			}

			selected := row == 0
			wantRow := libraryMatchedBookRow(labels[row], contentWidth, selected, theme.FooterText, theme.FocusColor)
			wantCells := parseLibraryCountStyledLine(t, wantRow, theme.FooterText, theme.FooterBackground)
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
				for column := 1; column <= 5; column++ {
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
		screen := &libraryScreen{
			source: source,
			mode:   librarySearchAll,
			query:  "old",
			order:  library.BookOrderAuthor,
		}
		defer screen.cancelSearch()

		screen.requestSearch(0, library.EntryID{}, enqueue)
		oldCall := receiveLibraryScreenEvent(t, requests)
		if oldCall.text != "old" || oldCall.scope != library.BookScopeAll || oldCall.order != library.BookOrderAuthor {
			t.Fatalf("old request = %+v, want all/old/author", oldCall)
		}
		oldBooks := libraryCountTestBooks(library.SearchResultLimit)
		replies <- libraryCountReply{books: oldBooks, total: 502}
		oldApply := receiveLibraryScreenEvent(t, callbacks)

		if !screen.edit(0, 'x') || screen.query != "oldx" {
			t.Fatalf("query edit left %q, want oldx", screen.query)
		}
		screen.applySortOrder(library.BookOrderTitle, enqueue)
		newCall := receiveLibraryScreenEvent(t, requests)
		if newCall.text != "oldx" || newCall.scope != library.BookScopeAll || newCall.order != library.BookOrderTitle {
			t.Fatalf("new request = %+v, want all/oldx/title", newCall)
		}
		newBooks := libraryCountTestBooks(20)
		replies <- libraryCountReply{books: newBooks, total: len(newBooks)}
		newApply := receiveLibraryScreenEvent(t, callbacks)
		if !screen.pending {
			t.Fatal("new result arrived without pending state")
		}
		newApply()
		if screen.pending || screen.results.total != len(newBooks) ||
			!slices.Equal(entryKeysForTest(screen.results.books), entryKeysForTest(newBooks)) {
			t.Fatalf("new results = total %d len %d pending=%t, want total %d len %d",
				screen.results.total, len(screen.results.books), screen.pending, len(newBooks), len(newBooks))
		}
		screen.selection = openList{selected: 12, top: 5}
		beforeTitle, beforeLines := renderLibraryCountPane(t, screen, 40, 8)
		if !strings.Contains(beforeTitle, "[Books] 20") || strings.Contains(beforeTitle, "502") {
			t.Fatalf("active title = %q, want [Books] 20 without stale total", beforeTitle)
		}
		if got, want := libraryCountRenderedScrollbar(t, beforeLines, 40, 8), libraryCountTileExpectedScrollbar(8, 5, len(newBooks)); got != want {
			t.Fatalf("active scrollbar = %q, want %q", got, want)
		}

		oldApply()
		if screen.query != "oldx" || screen.order != library.BookOrderTitle ||
			screen.pending || screen.selection != (openList{selected: 12, top: 5}) ||
			screen.results.total != len(newBooks) ||
			!slices.Equal(entryKeysForTest(screen.results.books), entryKeysForTest(newBooks)) {
			t.Fatalf("stale reply changed state: query=%q order=%d pending=%t selection=%+v total=%d books=%v",
				screen.query, screen.order, screen.pending, screen.selection,
				screen.results.total, entryKeysForTest(screen.results.books))
		}
		afterTitle, afterLines := renderLibraryCountPane(t, screen, 40, 8)
		if afterTitle != beforeTitle || !slices.Equal(afterLines, beforeLines) {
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
		screen := &libraryScreen{
			source: source,
			mode:   librarySearchAll,
			query:  "old",
			order:  library.BookOrderTitle,
		}
		defer screen.cancelSearch()

		screen.requestSearch(0, library.EntryID{}, enqueue)
		oldRequest := receiveLibraryScreenEvent(t, oldCall)
		canceledCtx := oldRequest.ctx
		if oldRequest.goroutine == 0 {
			t.Fatal("could not determine canceled worker goroutine ID")
		}
		if !screen.edit(0, 'x') || screen.query != "oldx" {
			t.Fatalf("query edit left %q, want oldx", screen.query)
		}
		if !errors.Is(canceledCtx.Err(), context.Canceled) {
			t.Fatalf("old context err = %v, want context.Canceled", canceledCtx.Err())
		}
		screen.requestSearch(0, library.EntryID{}, enqueue)
		newApply := receiveLibraryScreenEvent(t, callbacks)
		newApply()
		if screen.pending || screen.results.total != len(newBooks) ||
			!slices.Equal(entryKeysForTest(screen.results.books), entryKeysForTest(newBooks)) {
			t.Fatalf("new results = total %d len %d pending=%t, want %d books",
				screen.results.total, len(screen.results.books), screen.pending, len(newBooks))
		}
		screen.selection = openList{selected: 12, top: 5}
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
		if screen.query != "oldx" || screen.order != library.BookOrderTitle ||
			screen.pending || screen.selection != (openList{selected: 12, top: 5}) ||
			screen.results.total != len(newBooks) ||
			!slices.Equal(entryKeysForTest(screen.results.books), entryKeysForTest(newBooks)) {
			t.Fatalf("canceled result changed state: query=%q order=%d pending=%t selection=%+v total=%d books=%v",
				screen.query, screen.order, screen.pending, screen.selection,
				screen.results.total, entryKeysForTest(screen.results.books))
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

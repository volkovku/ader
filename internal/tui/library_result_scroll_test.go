package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"ader/internal/library"

	"github.com/mattn/go-runewidth"
)

const (
	scrollTestPrefixWidth   = 8
	scrollTestMinBodyWidth  = 4
	scrollTestNoRatingColor = 240
	scrollTestCatalogSchema = "AUTHOR;TITLE;FILE;EXT;DEL;LIBRATE"
)

func libraryTestDisplay(t *testing.T, label library.BookLabel) ([]rune, []LibraryLabelCluster, []bool) {
	t.Helper()
	sanitized := DisplayOpenText(label.Text)
	display, clusters := LibraryLabelDisplayRunes(sanitized)
	matched := make([]bool, len(clusters))
	for _, span := range label.Matches {
		start, end := span.Start, span.End
		if start < 0 {
			start = 0
		}
		if end > len(label.Text) {
			end = len(label.Text)
		}
		if start >= end {
			continue
		}
		startRune := utf8.RuneCountInString(label.Text[:start])
		endRune := utf8.RuneCountInString(label.Text[:end])
		for index, cluster := range clusters {
			if cluster.SanitizedStart < endRune && cluster.SanitizedEnd > startRune {
				matched[index] = true
			}
		}
	}
	return display, clusters, matched
}

func libraryTestClusterWidth(display []rune, cluster LibraryLabelCluster) int {
	width := 0
	for _, ch := range display[cluster.DisplayStart:cluster.DisplayEnd] {
		width += runewidth.RuneWidth(ch)
	}
	return width
}

func libraryTestClippingMarker() (string, int) {
	ellipsisWidth := runewidth.RuneWidth('…')
	if ellipsisWidth > 1 && runewidth.IsAmbiguousWidth('…') {
		return "...", 3
	}
	return "…", max(1, ellipsisWidth)
}

func libraryTestExpectedLast(t *testing.T, label library.BookLabel, bodyWidth int) int {
	t.Helper()
	display, clusters, _ := libraryTestDisplay(t, label)
	if len(clusters) == 0 {
		return 0
	}
	widths := make([]int, len(clusters))
	for index, cluster := range clusters {
		widths[index] = libraryTestClusterWidth(display, cluster)
	}
	for start := 0; start < len(clusters); start++ {
		total := 0
		for index := start; index < len(clusters); index++ {
			total += widths[index]
		}
		if total <= bodyWidth {
			return start
		}
	}
	return len(clusters) - 1
}

func libraryTestAppendCluster(
	cells []libraryCountStyledCell,
	display []rune,
	cluster LibraryLabelCluster,
	matched bool,
	normal, accent, background int,
	selected bool,
) []libraryCountStyledCell {
	fg := normal
	if matched {
		fg = accent
	}
	for _, ch := range display[cluster.DisplayStart:cluster.DisplayEnd] {
		cells = append(cells, libraryCountStyledCell{ch: ch, fg: fg, bg: background, reverse: selected})
		if runewidth.RuneWidth(ch) == 2 {
			cells = append(cells, libraryCountStyledCell{ch: ' ', fg: fg, bg: background, reverse: selected})
		}
	}
	return cells
}

// libraryTestBookRowCells builds the expected rendered cell representation for
// one book row at the given content width (excluding the pane margin and
// scrollbar column). offset is the selected row's scroll offset in grapheme
// clusters; offset zero is the canonical clipped starting frame.
func libraryTestBookRowCells(
	t *testing.T,
	label library.BookLabel,
	present bool,
	score uint8,
	width int,
	selected bool,
	offset int,
	theme Theme,
) []libraryCountStyledCell {
	t.Helper()
	normal := libraryCountAttrIndex(theme.FooterText)
	accent := libraryCountAttrIndex(theme.FocusColor)
	background := libraryCountAttrIndex(theme.FooterBackground)

	prefixPresent := width >= scrollTestPrefixWidth+scrollTestMinBodyWidth
	bodyWidth := width
	if prefixPresent {
		bodyWidth -= scrollTestPrefixWidth
	}
	if bodyWidth < 1 {
		t.Fatalf("content width %d leaves no body cells", width)
	}

	cells := []libraryCountStyledCell{{ch: ' ', fg: normal, bg: background}}
	if prefixPresent {
		prefixColor := scrollTestNoRatingColor
		prefixText := "--- -"
		if present {
			if int(score) >= len(libraryRatingFaces) {
				t.Fatalf("unexpected rating score %d", score)
			}
			prefixColor = libraryRatingColors[score]
			prefixText = fmt.Sprintf("%s %c", libraryRatingFaces[score], '0'+score)
		}
		for _, ch := range prefixText {
			cells = append(cells, libraryCountStyledCell{ch: ch, fg: prefixColor, bg: background, reverse: selected})
		}
		for _, ch := range " | " {
			cells = append(cells, libraryCountStyledCell{ch: ch, fg: normal, bg: background, reverse: selected})
		}
	}

	display, clusters, matched := libraryTestDisplay(t, label)
	var body []libraryCountStyledCell
	if offset == 0 {
		total := 0
		for _, cluster := range clusters {
			total += libraryTestClusterWidth(display, cluster)
		}
		if total <= bodyWidth {
			for index, cluster := range clusters {
				body = libraryTestAppendCluster(body, display, cluster, matched[index], normal, accent, background, selected)
			}
		} else {
			marker, markerWidth := libraryTestClippingMarker()
			if markerWidth > bodyWidth {
				marker, markerWidth = "", 0
			}
			budget := bodyWidth - markerWidth
			used := 0
			for index, cluster := range clusters {
				clusterWidth := libraryTestClusterWidth(display, cluster)
				if used+clusterWidth > budget {
					break
				}
				used += clusterWidth
				body = libraryTestAppendCluster(body, display, cluster, matched[index], normal, accent, background, selected)
			}
			markerCells := 0
			for _, ch := range marker {
				body = append(body, libraryCountStyledCell{ch: ch, fg: normal, bg: background, reverse: selected})
				markerCells++
			}
			for ; markerCells < markerWidth; markerCells++ {
				body = append(body, libraryCountStyledCell{ch: ' ', fg: normal, bg: background, reverse: selected})
			}
		}
	} else {
		if offset < 0 || offset >= len(clusters) {
			t.Fatalf("scroll offset %d out of range for %d clusters in %q", offset, len(clusters), label.Text)
		}
		used := 0
		for index := offset; index < len(clusters); index++ {
			clusterWidth := libraryTestClusterWidth(display, clusters[index])
			if used+clusterWidth > bodyWidth {
				break
			}
			used += clusterWidth
			body = libraryTestAppendCluster(body, display, clusters[index], matched[index], normal, accent, background, selected)
		}
	}
	if len(body) > bodyWidth {
		t.Fatalf("expected body for %q offset %d width %d rendered %d cells, exceeding %d",
			label.Text, offset, bodyWidth, len(body), bodyWidth)
	}
	if selected {
		for len(body) < bodyWidth {
			body = append(body, libraryCountStyledCell{ch: ' ', fg: normal, bg: background, reverse: true})
		}
	}
	return append(cells, body...)
}

func libraryTestRenderRows(
	t *testing.T,
	screen *LibrarySearchPresenter,
	contentWidth, rows int,
) [][]libraryCountStyledCell {
	t.Helper()
	_, g := renderLibraryCountPaneView(t, screen, contentWidth+2, rows)
	view, err := g.View(LibraryResultsView)
	if err != nil {
		t.Fatalf("results view: %v", err)
	}
	return trimLibraryRatingRows(libraryCountViewStyledCells(t, view))
}

func libraryTestRequireCellRows(
	t *testing.T,
	got, want []libraryCountStyledCell,
	description string,
) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s rendered %d cells, want %d:\n got=%+v\nwant=%+v", description, len(got), len(want), got, want)
	}
	for column := range want {
		if got[column] != want[column] {
			t.Errorf("%s column %d = %+v, want %+v", description, column, got[column], want[column])
		}
	}
}

func libraryTestRequireScrollState(
	t *testing.T,
	screen *LibrarySearchPresenter,
	entry library.Entry,
	label library.BookLabel,
	bodyWidth, wantOffset int,
	description string,
) *LibraryResultScroll {
	t.Helper()
	scroll := screen.ResultScroll
	if scroll == nil {
		t.Fatalf("%s: selected overflowing row did not prepare result scroll state", description)
	}
	if scroll.Entry != entry.ID {
		t.Errorf("%s: scroll entry = %v, want %v", description, scroll.Entry, entry.ID)
	}
	if scroll.Width != bodyWidth {
		t.Errorf("%s: scroll body width = %d, want %d", description, scroll.Width, bodyWidth)
	}
	if len(scroll.Label.Matches) != len(label.Matches) || !slices.Equal(scroll.Label.Matches, label.Matches) ||
		scroll.Label.Text != label.Text {
		t.Errorf("%s: scroll label = %+v, want %+v", description, scroll.Label, label)
	}
	display, clusters, _ := libraryTestDisplay(t, label)
	if !slices.Equal(scroll.Display, display) {
		t.Errorf("%s: scroll display = %q, want %q", description, string(scroll.Display), string(display))
	}
	if !slices.Equal(scroll.Clusters, clusters) {
		t.Errorf("%s: scroll clusters = %+v, want %+v", description, scroll.Clusters, clusters)
	}
	wantLast := libraryTestExpectedLast(t, label, bodyWidth)
	if scroll.Last != wantLast {
		t.Errorf("%s: scroll last = %d, want %d", description, scroll.Last, wantLast)
	}
	if scroll.Offset != wantOffset {
		t.Errorf("%s: scroll offset = %d, want %d", description, scroll.Offset, wantOffset)
	}
	if scroll.Timer != nil {
		t.Errorf("%s: headless draw armed result scroll timer", description)
	}
	return scroll
}

func newScrollInvalidationScreen(
	entries []library.Entry,
	labels []library.BookLabel,
	selected int,
) *LibrarySearchPresenter {
	return &LibrarySearchPresenter{
		Mode:    LibrarySearchAll,
		Query:   "Writer",
		Order:   LibraryDefaultOrder,
		Results: LibrarySearchResult{Books: slices.Clone(entries), Total: len(entries), BookLabels: slices.Clone(labels)},
		Selection: OpenList{
			Selected: selected,
		},
	}
}

func TestTC01_LibraryResultScrollViewportPrefixAndGraphemes(t *testing.T) {
	if LibraryBookPrefixWidth != scrollTestPrefixWidth ||
		LibraryBookMinBodyWidth != scrollTestMinBodyWidth ||
		LibraryBookNoRatingColor != scrollTestNoRatingColor {
		t.Fatalf("marquee contract constants changed: prefix=%d minBody=%d noRating=%d",
			LibraryBookPrefixWidth, LibraryBookMinBodyWidth, LibraryBookNoRatingColor)
	}
	theme := libraryRatingTestTheme(t)
	root := t.TempDir()
	writeLibraryRatingCatalog(t, root, scrollTestCatalogSchema,
		tuiINPXRow("Aq\u0301 漢 Writer", "Long Needle Tail", "selected", "fb2", "0", "5"),
		tuiINPXRow("Plain Writer", "Unselected Needle Long Unrated Book Title For Static Clip", "unselected", "fb2", "0", ""),
	)
	dir := newLibraryRatingDirectory(t, root)
	searched, _, err := dir.FindBooks(context.Background(), "Needle", library.BookScopeAll, library.BookOrderSource)
	if err != nil {
		t.Fatalf("FindBooks(Needle): %v", err)
	}
	if len(searched) != 2 {
		t.Fatalf("FindBooks(Needle) returned %d entries, want 2: %+v", len(searched), searched)
	}
	selectedEntry := libraryRatingEntryByTitle(t, searched, "Long Needle Tail")
	unselectedEntry := libraryRatingEntryByTitle(t, searched, "Unselected Needle Long Unrated Book Title For Static Clip")
	entries := []library.Entry{selectedEntry, unselectedEntry}
	labels := expectedBookLabels(t, "Needle", library.BookScopeAll, entries)
	if len(labels) != 2 || !strings.Contains(labels[0].Text, "Aq\u0301") ||
		!strings.Contains(labels[0].Text, "漢") {
		t.Fatalf("selected labels = %+v, want decomposed and wide fixture label", labels)
	}
	if len(labels[0].Matches) == 0 {
		t.Fatalf("selected label %q has no Needle match spans", labels[0].Text)
	}

	normal := libraryCountAttrIndex(theme.FooterText)
	accent := libraryCountAttrIndex(theme.FocusColor)
	background := libraryCountAttrIndex(theme.FooterBackground)

	for _, width := range []int{11, 12, 13, 20} {
		t.Run(fmt.Sprintf("content width %d", width), func(t *testing.T) {
			screen := &LibrarySearchPresenter{
				Mode:    LibrarySearchAll,
				Query:   "Needle",
				Order:   LibraryDefaultOrder,
				Results: LibrarySearchResult{Books: entries, Total: len(entries), BookLabels: labels},
				Selection: OpenList{
					Selected: 0,
				},
			}
			prefixPresent := width >= scrollTestPrefixWidth+scrollTestMinBodyWidth
			bodyWidth := width
			if prefixPresent {
				bodyWidth = width - scrollTestPrefixWidth
			}
			rows := libraryTestRenderRows(t, screen, width, 2)
			if len(rows) != 2 {
				t.Fatalf("rendered %d rows, want 2", len(rows))
			}
			scroll := libraryTestRequireScrollState(t, screen, selectedEntry, labels[0], bodyWidth, 0, "initial")
			if scroll.Last <= 1 {
				t.Fatalf("fixture label %q must overflow into multiple offsets, last = %d", labels[0].Text, scroll.Last)
			}
			expectedStart := libraryTestBookRowCells(t, labels[0], true, 5, width, true, 0, theme)
			expectedUnselected := libraryTestBookRowCells(t, labels[1], false, 0, width, false, 0, theme)
			libraryTestRequireCellRows(t, rows[0], expectedStart, "initial selected row")
			libraryTestRequireCellRows(t, rows[1], expectedUnselected, "initial unselected row")
			staticUnselected := slices.Clone(rows[1])

			var fixedPrefix []libraryCountStyledCell
			if prefixPresent {
				if len(rows[0]) < 9 {
					t.Fatalf("selected row has %d cells, too short for fixed prefix", len(rows[0]))
				}
				fixedPrefix = slices.Clone(rows[0][1:9])
				if rows[0][6].ch != ' ' || rows[0][7].ch != '|' || rows[0][8].ch != ' ' {
					t.Errorf("separator cells = %q %q %q, want space, |, space",
						rows[0][6].ch, rows[0][7].ch, rows[0][8].ch)
				}
				for column := 6; column <= 8; column++ {
					if rows[0][column].fg != normal {
						t.Errorf("separator column %d foreground = %d, want normal %d",
							column, rows[0][column].fg, normal)
					}
				}
			} else {
				if len(rows[0]) < 2 || rows[0][1].ch == ':' || rows[0][1].ch == '-' {
					t.Errorf("width %d unexpectedly rendered a rating prefix: %+v", width, rows[0])
				}
				for column, cell := range rows[0] {
					if cell.fg == scrollTestNoRatingColor {
						t.Errorf("width %d column %d used no-rating color without prefix: %+v", width, column, cell)
					}
					for _, color := range libraryRatingColors {
						if cell.fg == color {
							t.Errorf("width %d column %d used rating color %d without prefix: %+v",
								width, column, color, cell)
						}
					}
				}
			}

			var accentedFrames strings.Builder
			sawFullNeedleAccent := false
			for offset := 0; offset <= scroll.Last; offset++ {
				if offset > 0 {
					scroll.Advance()
					if scroll.Offset != offset {
						t.Fatalf("advance to offset %d left offset %d", offset, scroll.Offset)
					}
				}
				rows = libraryTestRenderRows(t, screen, width, 2)
				if len(rows) != 2 {
					t.Fatalf("offset %d rendered %d rows, want 2", offset, len(rows))
				}
				if screen.ResultScroll != scroll {
					t.Fatalf("offset %d replaced prepared scroll state", offset)
				}
				if scroll.Offset != offset {
					t.Fatalf("offset %d redraw left scroll offset %d", offset, scroll.Offset)
				}
				expected := libraryTestBookRowCells(t, labels[0], true, 5, width, true, offset, theme)
				libraryTestRequireCellRows(t, rows[0], expected, fmt.Sprintf("selected row offset %d", offset))
				libraryTestRequireCellRows(t, rows[1], staticUnselected, fmt.Sprintf("static unselected row at offset %d", offset))

				if prefixPresent {
					if !slices.Equal(rows[0][1:9], fixedPrefix) {
						t.Errorf("offset %d moved or restyled fixed prefix: got %+v want %+v",
							offset, rows[0][1:9], fixedPrefix)
					}
				}
				for column, cell := range rows[0] {
					if cell.bg != background {
						t.Errorf("offset %d column %d background = %d, want %d", offset, column, cell.bg, background)
					}
					if column == 0 && cell.reverse {
						t.Errorf("offset %d leading margin unexpectedly reverse: %+v", offset, cell)
					}
					if column > 0 && !cell.reverse {
						t.Errorf("offset %d selected column %d lost reverse: %+v", offset, column, cell)
					}
				}

				bodyStart := 1
				if prefixPresent {
					bodyStart = 1 + scrollTestPrefixWidth
				}
				bodyCells := rows[0][bodyStart:]
				var bodyText strings.Builder
				for index, cell := range bodyCells {
					bodyText.WriteRune(cell.ch)
					if cell.ch == '漢' {
						if index+1 >= len(bodyCells) || bodyCells[index+1].ch != ' ' ||
							bodyCells[index+1].fg != cell.fg || bodyCells[index+1].bg != cell.bg ||
							bodyCells[index+1].reverse != cell.reverse {
							t.Errorf("offset %d split wide glyph 漢 at body cell %d: %+v", offset, index, bodyCells)
						}
					}
				}
				text := bodyText.String()
				hasDecomposed := strings.Contains(text, "q<U+0301>")
				if (strings.ContainsAny(text, "<>") || strings.Contains(text, "U+0301")) && !hasDecomposed {
					t.Errorf("offset %d emitted partial decomposed grapheme in body %q", offset, text)
				}
				gotAccent := libraryRatingAccentedText(rows[0], accent)
				wantAccent := libraryRatingAccentedText(expected, accent)
				if gotAccent != wantAccent {
					t.Errorf("offset %d accent text = %q, want %q", offset, gotAccent, wantAccent)
				}
				if offset == 0 && gotAccent != "" {
					t.Errorf("offset 0 accent text = %q, want none before match enters body %q", gotAccent, text)
				}
				if gotAccent != "" {
					accentedFrames.WriteString(gotAccent)
					accentedFrames.WriteByte('|')
				}
				if strings.Contains(text, "Needle") {
					if !strings.Contains(gotAccent, "Needle") {
						t.Errorf("offset %d visible Needle body %q accent = %q, want all matched runes accented",
							offset, text, gotAccent)
					}
					sawFullNeedleAccent = true
				}
			}
			if accentedFrames.Len() == 0 {
				t.Fatal("scroll cycle never rendered accent match cells")
			}
			if (width == 11 || width == 20) && !sawFullNeedleAccent {
				t.Errorf("width %d scroll cycle never brought the full Needle match into view", width)
			}

			scroll.Advance()
			if scroll.Offset != 0 {
				t.Errorf("advance after last offset %d did not wrap to 0", scroll.Offset)
			}
			rows = libraryTestRenderRows(t, screen, width, 2)
			libraryTestRequireCellRows(t, rows[0], expectedStart, "wrapped selected row")
			libraryTestRequireCellRows(t, rows[1], staticUnselected, "wrapped static unselected row")
		})
	}

	t.Run("ambiguous width ellipsis keeps scrollbar in last column", func(t *testing.T) {
		oldEastAsian := runewidth.EastAsianWidth
		oldDefault := runewidth.DefaultCondition
		oldCondition := *oldDefault
		runewidth.EastAsianWidth = true
		runewidth.DefaultCondition.EastAsianWidth = true
		defer func() {
			runewidth.EastAsianWidth = oldEastAsian
			runewidth.DefaultCondition = oldDefault
			*oldDefault = oldCondition
		}()
		if got := runewidth.RuneWidth('…'); got != 2 {
			t.Fatalf("ambiguous ellipsis width = %d, want 2", got)
		}
		if marker, width := libraryTestClippingMarker(); marker != "..." || width != 3 {
			t.Fatalf("ambiguous clipping marker = %q width %d, want ASCII ... width 3", marker, width)
		}

		const (
			contentWidth = 12
			rowCount     = 1
		)
		screen := &LibrarySearchPresenter{
			Mode:    LibrarySearchAll,
			Query:   "Needle",
			Order:   LibraryDefaultOrder,
			Results: LibrarySearchResult{Books: entries, Total: len(entries), BookLabels: labels},
			Selection: OpenList{
				Selected: 0,
			},
		}
		_, g := renderLibraryCountPaneView(t, screen, contentWidth+2, rowCount)
		view, err := g.View(LibraryResultsView)
		if err != nil {
			t.Fatalf("results view: %v", err)
		}
		columns, viewRows := view.Size()
		if columns != contentWidth+2 || viewRows != rowCount {
			t.Fatalf("results view size = %dx%d, want %dx%d", columns, viewRows, contentWidth+2, rowCount)
		}
		styled := trimLibraryRatingRows(libraryCountViewStyledCells(t, view))
		if len(styled) != rowCount {
			t.Fatalf("ambiguous width rendered %d rows, want %d", len(styled), rowCount)
		}
		libraryTestRequireScrollState(t, screen, selectedEntry, labels[0], contentWidth-scrollTestPrefixWidth, 0, "ambiguous initial")
		expected := libraryTestBookRowCells(t, labels[0], true, 5, contentWidth, true, 0, theme)
		if len(expected) != columns-1 {
			t.Fatalf("ambiguous selected row expected %d content cells, want %d", len(expected), columns-1)
		}
		gotRow := styled[0]
		if len(gotRow) != columns {
			t.Fatalf("ambiguous selected row pane width = %d cells, want %d: %+v", len(gotRow), columns, gotRow)
		}
		bar := libraryCountExpectedScrollbar(rowCount, 0, len(entries))
		if len(bar) != rowCount || len([]rune(bar[0])) != 1 {
			t.Fatalf("expected scrollbar = %q, want one cell", bar)
		}
		wantScroll := []rune(bar[0])[0]
		for column, cell := range gotRow[:columns-1] {
			if cell.ch == '░' || cell.ch == '▓' {
				t.Errorf("ambiguous selected row column %d contains scrollbar glyph %q", column, cell.ch)
			}
			if cell.ch == '…' {
				t.Errorf("ambiguous selected row column %d emitted single-glyph ellipsis", column)
			}
		}
		bodyStart := 1 + scrollTestPrefixWidth
		bodyRunes := make([]rune, 0, columns-1-bodyStart)
		for _, cell := range gotRow[bodyStart : columns-1] {
			bodyRunes = append(bodyRunes, cell.ch)
		}
		bodyText := string(bodyRunes)
		if !strings.Contains(bodyText, "...") {
			t.Fatalf("ambiguous selected body = %q, want ASCII ... marker", bodyText)
		}
		dots := 0
		for column := columns - 2; column >= bodyStart && gotRow[column].ch == '.'; column-- {
			dots++
		}
		if dots != 3 {
			t.Errorf("ambiguous selected row has %d dots immediately before scrollbar, want 3: body=%q", dots, bodyText)
		}
		scrollCell := gotRow[columns-1]
		if scrollCell.ch != wantScroll {
			t.Errorf("ambiguous selected row last column = %q, want scrollbar %q", scrollCell.ch, wantScroll)
		}
		if scrollCell.fg != normal || scrollCell.bg != background || scrollCell.reverse {
			t.Errorf("ambiguous selected row scrollbar style = %+v, want normal fg=%d bg=%d without reverse",
				scrollCell, normal, background)
		}
		libraryTestRequireCellRows(t, gotRow[:columns-1], expected, "ambiguous selected row")
	})
}

func TestTC02_LibraryResultScrollInvalidationAndStaticRows(t *testing.T) {
	theme := libraryRatingTestTheme(t)
	root := t.TempDir()
	writeLibraryRatingCatalog(t, root, scrollTestCatalogSchema,
		tuiINPXRow("Alpha Writer", "First Very Long Scroll Label For Cycle", "alpha", "fb2", "0", "5"),
		tuiINPXRow("Fit Writer", "Ok", "fit", "fb2", "0", ""),
		tuiINPXRow("Beta Writer", "Third Very Long Scroll Label For Clamp", "beta", "fb2", "0", "3"),
	)
	dir := newLibraryRatingDirectory(t, root)
	searched, _, err := dir.FindBooks(context.Background(), "Writer", library.BookScopeAll, library.BookOrderSource)
	if err != nil {
		t.Fatalf("FindBooks(Writer): %v", err)
	}
	if len(searched) != 3 {
		t.Fatalf("FindBooks(Writer) returned %d entries, want 3: %+v", len(searched), searched)
	}
	entries := []library.Entry{
		libraryRatingEntryByTitle(t, searched, "First Very Long Scroll Label For Cycle"),
		libraryRatingEntryByTitle(t, searched, "Ok"),
		libraryRatingEntryByTitle(t, searched, "Third Very Long Scroll Label For Clamp"),
	}
	labels := expectedBookLabels(t, "Writer", library.BookScopeAll, entries)
	if len(labels) != 3 {
		t.Fatalf("labels = %d, want 3", len(labels))
	}

	const (
		width     = 24
		bodyWidth = width - scrollTestPrefixWidth
	)

	newScreen := func(selected int) *LibrarySearchPresenter {
		return newScrollInvalidationScreen(entries, labels, selected)
	}

	t.Run("move off scrolled row and back starts from beginning", func(t *testing.T) {
		screen := newScreen(0)
		rows := libraryTestRenderRows(t, screen, width, 3)
		scroll := libraryTestRequireScrollState(t, screen, entries[0], labels[0], bodyWidth, 0, "initial")
		scroll.Advance()
		rows = libraryTestRenderRows(t, screen, width, 3)
		if scroll.Offset != 1 {
			t.Fatalf("advance left scroll offset %d, want 1", scroll.Offset)
		}
		libraryTestRequireCellRows(t, rows[0],
			libraryTestBookRowCells(t, labels[0], true, 5, width, true, 1, theme), "scrolled selected row")
		scrolledRow := slices.Clone(rows[0])

		screen.Move(1)
		if screen.Selection.Selected != 1 {
			t.Fatalf("selection = %d, want 1", screen.Selection.Selected)
		}
		rows = libraryTestRenderRows(t, screen, width, 3)
		fitScroll := screen.ResultScroll
		if fitScroll != nil {
			if fitScroll.Last != 0 || fitScroll.Offset != 0 {
				t.Errorf("fitting row scroll state = last %d offset %d, want static", fitScroll.Last, fitScroll.Offset)
			}
			if fitScroll.Timer != nil {
				t.Errorf("fitting row headless draw armed timer")
			}
			fitScroll.Advance()
			if fitScroll.Offset != 0 {
				t.Errorf("fitting row advance changed offset to %d", fitScroll.Offset)
			}
		}
		expectedFit := libraryTestBookRowCells(t, labels[1], false, 0, width, true, 0, theme)
		libraryTestRequireCellRows(t, rows[1], expectedFit, "fitting selected row")
		expectedUnselected := libraryTestBookRowCells(t, labels[0], true, 5, width, false, 0, theme)
		libraryTestRequireCellRows(t, rows[0], expectedUnselected, "moved-off row static beginning")
		if slices.Equal(rows[0], scrolledRow) {
			t.Error("moved-off selected row did not restart from the beginning")
		}

		screen.Move(-1)
		if screen.Selection.Selected != 0 {
			t.Fatalf("selection = %d, want 0", screen.Selection.Selected)
		}
		rows = libraryTestRenderRows(t, screen, width, 3)
		restarted := libraryTestRequireScrollState(t, screen, entries[0], labels[0], bodyWidth, 0, "moved back")
		if slices.Equal(rows[0], scrolledRow) {
			t.Error("returning to the same row resumed the old offset instead of restarting")
		}
		libraryTestRequireCellRows(t, rows[0],
			libraryTestBookRowCells(t, labels[0], true, 5, width, true, 0, theme), "restarted selected row")
		restarted.Advance()
		rows = libraryTestRenderRows(t, screen, width, 3)
		libraryTestRequireCellRows(t, rows[0],
			libraryTestBookRowCells(t, labels[0], true, 5, width, true, 1, theme), "next cycle after restart")
	})

	t.Run("clamped selection edges continue the current cycle", func(t *testing.T) {
		screen := newScreen(0)
		rows := libraryTestRenderRows(t, screen, width, 3)
		scroll := libraryTestRequireScrollState(t, screen, entries[0], labels[0], bodyWidth, 0, "top initial")
		scroll.Advance()
		rows = libraryTestRenderRows(t, screen, width, 3)
		expectedTop := libraryTestBookRowCells(t, labels[0], true, 5, width, true, 1, theme)
		libraryTestRequireCellRows(t, rows[0], expectedTop, "top before clamp")

		screen.Move(-1)
		if screen.Selection.Selected != 0 {
			t.Fatalf("top clamp moved selection to %d", screen.Selection.Selected)
		}
		rows = libraryTestRenderRows(t, screen, width, 3)
		if screen.ResultScroll != scroll || scroll.Offset != 1 {
			t.Fatalf("top clamp restarted cycle: sameState=%t offset=%d, want true and 1",
				screen.ResultScroll == scroll, scroll.Offset)
		}
		libraryTestRequireCellRows(t, rows[0], expectedTop, "top after clamp")
		scroll.Advance()
		rows = libraryTestRenderRows(t, screen, width, 3)
		libraryTestRequireCellRows(t, rows[0],
			libraryTestBookRowCells(t, labels[0], true, 5, width, true, 2, theme), "top continuation")

		screen.Move(2)
		if screen.Selection.Selected != 2 {
			t.Fatalf("selection = %d, want 2", screen.Selection.Selected)
		}
		rows = libraryTestRenderRows(t, screen, width, 3)
		bottom := libraryTestRequireScrollState(t, screen, entries[2], labels[2], bodyWidth, 0, "bottom initial")
		bottom.Advance()
		rows = libraryTestRenderRows(t, screen, width, 3)
		expectedBottom := libraryTestBookRowCells(t, labels[2], true, 3, width, true, 1, theme)
		libraryTestRequireCellRows(t, rows[2], expectedBottom, "bottom before clamp")
		screen.Move(1)
		if screen.Selection.Selected != 2 {
			t.Fatalf("bottom clamp moved selection to %d", screen.Selection.Selected)
		}
		rows = libraryTestRenderRows(t, screen, width, 3)
		if screen.ResultScroll != bottom || bottom.Offset != 1 {
			t.Fatalf("bottom clamp restarted cycle: sameState=%t offset=%d, want true and 1",
				screen.ResultScroll == bottom, bottom.Offset)
		}
		libraryTestRequireCellRows(t, rows[2], expectedBottom, "bottom after clamp")
	})

	t.Run("width change invalidates cycle", func(t *testing.T) {
		screen := newScreen(0)
		rows := libraryTestRenderRows(t, screen, width, 3)
		scroll := libraryTestRequireScrollState(t, screen, entries[0], labels[0], bodyWidth, 0, "width 24 initial")
		scroll.Advance()
		rows = libraryTestRenderRows(t, screen, width, 3)
		if scroll.Offset != 1 {
			t.Fatalf("offset = %d, want 1", scroll.Offset)
		}

		const wider = 30
		rows = libraryTestRenderRows(t, screen, wider, 3)
		widerScroll := libraryTestRequireScrollState(t, screen, entries[0], labels[0], wider-scrollTestPrefixWidth, 0, "wider")
		libraryTestRequireCellRows(t, rows[0],
			libraryTestBookRowCells(t, labels[0], true, 5, wider, true, 0, theme), "wider selected row")
		widerScroll.Advance()
		rows = libraryTestRenderRows(t, screen, wider, 3)
		if widerScroll.Offset != 1 {
			t.Fatalf("wider offset = %d, want 1", widerScroll.Offset)
		}

		const narrow = 11
		rows = libraryTestRenderRows(t, screen, narrow, 3)
		narrowScroll := libraryTestRequireScrollState(t, screen, entries[0], labels[0], narrow, 0, "below prefix threshold")
		libraryTestRequireCellRows(t, rows[0],
			libraryTestBookRowCells(t, labels[0], true, 5, narrow, true, 0, theme), "narrow selected row")
		narrowScroll.Advance()
		rows = libraryTestRenderRows(t, screen, narrow, 3)
		libraryTestRequireCellRows(t, rows[0],
			libraryTestBookRowCells(t, labels[0], true, 5, narrow, true, 1, theme), "narrow next offset")
	})

	t.Run("results replacement invalidates same entry and text", func(t *testing.T) {
		screen := newScreen(0)
		rows := libraryTestRenderRows(t, screen, width, 3)
		scroll := libraryTestRequireScrollState(t, screen, entries[0], labels[0], bodyWidth, 0, "before replacement")
		scroll.Advance()
		rows = libraryTestRenderRows(t, screen, width, 3)
		if scroll.Offset != 1 {
			t.Fatalf("offset = %d, want 1", scroll.Offset)
		}
		screen.Source = libraryScreenSourceStub{
			findBooks: func(context.Context, string, library.BookScope, library.BookOrder) ([]library.Entry, int, error) {
				return slices.Clone(entries), len(entries), nil
			},
		}
		callbacks := make(chan func(), 1)
		screen.RequestSearch(0, entries[0].ID, func(apply func()) { callbacks <- apply })
		if !screen.Pending {
			t.Fatal("replacement request was not pending")
		}
		receiveLibraryScreenEvent(t, callbacks)()
		if screen.Pending || screen.Results.Err != nil {
			t.Fatalf("replacement apply pending=%t err=%v", screen.Pending, screen.Results.Err)
		}
		if len(screen.Results.BookLabels) != len(entries) {
			t.Fatalf("replacement labels = %d, want %d", len(screen.Results.BookLabels), len(entries))
		}
		if screen.Selection.Selected != 0 {
			t.Fatalf("replacement selection = %d, want preserved entry index 0", screen.Selection.Selected)
		}
		rows = libraryTestRenderRows(t, screen, width, 3)
		libraryTestRequireScrollState(t, screen, entries[0], screen.Results.BookLabels[0], bodyWidth, 0, "after replacement")
		libraryTestRequireCellRows(t, rows[0],
			libraryTestBookRowCells(t, screen.Results.BookLabels[0], true, 5, width, true, 0, theme),
			"replaced results selected row")
	})

	t.Run("group transition invalidates same entry and text", func(t *testing.T) {
		screen := newScreen(0)
		rows := libraryTestRenderRows(t, screen, width, 3)
		scroll := libraryTestRequireScrollState(t, screen, entries[0], labels[0], bodyWidth, 0, "before group")
		scroll.Advance()
		rows = libraryTestRenderRows(t, screen, width, 3)
		if scroll.Offset != 1 {
			t.Fatalf("offset = %d, want 1", scroll.Offset)
		}
		screen.Source = libraryScreenSourceStub{
			findBooks: func(context.Context, string, library.BookScope, library.BookOrder) ([]library.Entry, int, error) {
				return slices.Clone(entries), len(entries), nil
			},
		}
		callbacks := make(chan func(), 1)
		screen.EnterGroup("Author Group", library.BookScopeAuthor, func(apply func()) { callbacks <- apply })
		if screen.Group == nil {
			t.Fatal("enterGroup did not install group")
		}
		receiveLibraryScreenEvent(t, callbacks)()
		if screen.Pending || screen.Results.Err != nil {
			t.Fatalf("group result pending=%t err=%v", screen.Pending, screen.Results.Err)
		}
		if len(screen.Results.BookLabels) != 0 {
			t.Fatalf("unfiltered group labels = %d, want plain rows", len(screen.Results.BookLabels))
		}
		plainLabel := library.BookLabel{Text: LibraryResultLabel(entries[0])}
		rows = libraryTestRenderRows(t, screen, width, 3)
		groupScroll := libraryTestRequireScrollState(t, screen, entries[0], plainLabel, bodyWidth, 0, "group applied")
		libraryTestRequireCellRows(t, rows[0],
			libraryTestBookRowCells(t, plainLabel, true, 5, width, true, 0, theme), "group selected row")
		groupScroll.Advance()
		rows = libraryTestRenderRows(t, screen, width, 3)
		if groupScroll.Offset != 1 {
			t.Fatalf("group offset = %d, want 1", groupScroll.Offset)
		}
		if !screen.CloseGroup() {
			t.Fatal("closeGroup returned false")
		}
		rows = libraryTestRenderRows(t, screen, width, 3)
		libraryTestRequireScrollState(t, screen, entries[0], labels[0], bodyWidth, 0, "group closed")
		libraryTestRequireCellRows(t, rows[0],
			libraryTestBookRowCells(t, labels[0], true, 5, width, true, 0, theme), "restored parent selected row")
	})

	t.Run("menus freeze background and restart fresh", func(t *testing.T) {
		for _, menuCase := range []struct {
			name  string
			open  func(*LibrarySearchPresenter)
			close func(*LibrarySearchPresenter)
		}{
			{
				name:  "book action menu",
				open:  func(s *LibrarySearchPresenter) { s.BookMenu = &LibraryBookMenu{EntryID: entries[0].ID} },
				close: func(s *LibrarySearchPresenter) { s.BookMenu = nil },
			},
			{
				name:  "sort menu",
				open:  func(s *LibrarySearchPresenter) { s.SortMenu = &LibrarySortMenu{Selected: LibraryDefaultOrder} },
				close: func(s *LibrarySearchPresenter) { s.SortMenu = nil },
			},
		} {
			t.Run(menuCase.name, func(t *testing.T) {
				screen := newScreen(0)
				rows := libraryTestRenderRows(t, screen, width, 3)
				scroll := libraryTestRequireScrollState(t, screen, entries[0], labels[0], bodyWidth, 0, "menu initial")
				scroll.Advance()
				rows = libraryTestRenderRows(t, screen, width, 3)
				if scroll.Offset != 1 {
					t.Fatalf("offset = %d, want 1", scroll.Offset)
				}
				menuCase.open(screen)
				rows = libraryTestRenderRows(t, screen, width, 3)
				if screen.ResultScroll != nil {
					t.Errorf("%s left scroll state active: %+v", menuCase.name, screen.ResultScroll)
				}
				expected0 := libraryTestBookRowCells(t, labels[0], true, 5, width, true, 0, theme)
				libraryTestRequireCellRows(t, rows[0], expected0, menuCase.name+" static background")

				menuCase.close(screen)
				rows = libraryTestRenderRows(t, screen, width, 3)
				fresh := libraryTestRequireScrollState(t, screen, entries[0], labels[0], bodyWidth, 0, menuCase.name+" dismissed")
				libraryTestRequireCellRows(t, rows[0], expected0, menuCase.name+" fresh background")
				fresh.Advance()
				rows = libraryTestRenderRows(t, screen, width, 3)
				libraryTestRequireCellRows(t, rows[0],
					libraryTestBookRowCells(t, labels[0], true, 5, width, true, 1, theme),
					menuCase.name+" resumed cycle")
			})
		}
	})

	t.Run("actual sort handlers discard cycle without intervening layout", func(t *testing.T) {
		screen := newScreen(0)
		screen.ResultsFocused = true
		rows := libraryTestRenderRows(t, screen, width, 3)
		oldScroll := libraryTestRequireScrollState(t, screen, entries[0], labels[0], bodyWidth, 0, "sort handlers initial")
		expectedInitial := libraryTestBookRowCells(t, labels[0], true, 5, width, true, 0, theme)
		libraryTestRequireCellRows(t, rows[0], expectedInitial, "sort handlers initial row")
		oldScroll.Advance()
		rows = libraryTestRenderRows(t, screen, width, 3)
		if oldScroll.Offset != 1 {
			t.Fatalf("sort handlers initial offset = %d, want 1", oldScroll.Offset)
		}
		libraryTestRequireCellRows(t, rows[0],
			libraryTestBookRowCells(t, labels[0], true, 5, width, true, 1, theme), "sort handlers scrolled row")
		originalPrefix := slices.Clone(rows[0][1 : 1+scrollTestPrefixWidth])

		callbacks := make(chan func(), 1)
		screen.ScheduleResultScroll(func(apply func()) { callbacks <- apply })
		if screen.ResultScroll != oldScroll {
			t.Fatal("sort handlers schedule replaced active state")
		}
		applyOld := receiveLibraryScreenEvent(t, callbacks)
		if applyOld == nil {
			t.Fatal("missing queued old result scroll callback")
		}
		if oldScroll.Offset != 1 {
			t.Fatalf("old sort timer advanced before queued update ran: offset=%d", oldScroll.Offset)
		}

		r := AppPresenter{libraryScreen: screen}
		if err := terminalForTest(&r).librarySortShortcut(nil); err != nil {
			t.Fatalf("librarySortShortcut: %v", err)
		}
		if screen.SortMenu == nil {
			t.Fatal("librarySortShortcut did not open the sort menu")
		}
		if screen.ResultScroll != nil {
			t.Errorf("librarySortShortcut left active scroll state: %+v", screen.ResultScroll)
		}
		if oldScroll.Timer != nil {
			t.Errorf("librarySortShortcut left old timer armed: %v", oldScroll.Timer)
		}
		if err := terminalForTest(&r).closeLibrarySort(nil, false); err != nil {
			t.Fatalf("closeLibrarySort: %v", err)
		}
		if screen.SortMenu != nil {
			t.Errorf("closeLibrarySort left menu open: %+v", screen.SortMenu)
		}
		if screen.ResultScroll != nil {
			t.Errorf("closeLibrarySort left active scroll state: %+v", screen.ResultScroll)
		}

		rows = libraryTestRenderRows(t, screen, width, 3)
		fresh := libraryTestRequireScrollState(t, screen, entries[0], labels[0], bodyWidth, 0, "sort handlers fresh")
		if fresh == oldScroll {
			t.Fatal("sort handlers reused the discarded scroll state")
		}
		expectedFresh := libraryTestBookRowCells(t, labels[0], true, 5, width, true, 0, theme)
		libraryTestRequireCellRows(t, rows[0], expectedFresh, "sort handlers fresh row")
		if !slices.Equal(rows[0][1:1+scrollTestPrefixWidth], originalPrefix) {
			t.Errorf("sort handlers changed original prefix: got %+v want %+v",
				rows[0][1:1+scrollTestPrefixWidth], originalPrefix)
		}
		freshRow := slices.Clone(rows[0])

		applyOld()
		if screen.ResultScroll != fresh {
			t.Fatalf("stale tick replaced fresh state: got %p want %p", screen.ResultScroll, fresh)
		}
		if fresh.Offset != 0 {
			t.Errorf("stale tick advanced newly prepared row offset to %d", fresh.Offset)
		}
		if oldScroll.Offset != 1 {
			t.Errorf("stale tick advanced discarded state offset to %d", oldScroll.Offset)
		}
		if fresh.Timer != nil {
			t.Errorf("stale tick set fresh state timer: %v", fresh.Timer)
		}
		rows = libraryTestRenderRows(t, screen, width, 3)
		libraryTestRequireCellRows(t, rows[0], freshRow, "fresh row after stale old tick")
		if !slices.Equal(rows[0][1:1+scrollTestPrefixWidth], originalPrefix) {
			t.Errorf("fresh row after stale old tick changed prefix: got %+v want %+v",
				rows[0][1:1+scrollTestPrefixWidth], originalPrefix)
		}

		fresh.Advance()
		rows = libraryTestRenderRows(t, screen, width, 3)
		if fresh.Offset != 1 {
			t.Fatalf("fresh state offset = %d, want 1", fresh.Offset)
		}
		libraryTestRequireCellRows(t, rows[0],
			libraryTestBookRowCells(t, labels[0], true, 5, width, true, 1, theme),
			"fresh next offset after sort handlers")
		if !slices.Equal(rows[0][1:1+scrollTestPrefixWidth], originalPrefix) {
			t.Errorf("fresh next offset changed prefix: got %+v want %+v",
				rows[0][1:1+scrollTestPrefixWidth], originalPrefix)
		}
	})

	t.Run("fitting and ineligible rows remain static", func(t *testing.T) {
		screen := newScreen(1)
		rows := libraryTestRenderRows(t, screen, width, 3)
		expectedFit := libraryTestBookRowCells(t, labels[1], false, 0, width, true, 0, theme)
		libraryTestRequireCellRows(t, rows[1], expectedFit, "fit row static")
		if scroll := screen.ResultScroll; scroll != nil {
			if scroll.Last != 0 || scroll.Offset != 0 {
				t.Errorf("fit row state = last %d offset %d, want static", scroll.Last, scroll.Offset)
			}
			scroll.Advance()
			if scroll.Offset != 0 {
				t.Errorf("fit row advance changed offset to %d", scroll.Offset)
			}
		}
		rows = libraryTestRenderRows(t, screen, width, 3)
		libraryTestRequireCellRows(t, rows[1], expectedFit, "fit row after advance")

		pendingScreen := newScreen(0)
		libraryTestRenderRows(t, pendingScreen, width, 3)
		if pendingScreen.ResultScroll == nil {
			t.Fatal("fixture did not establish scroll state before pending")
		}
		pendingScreen.Pending = true
		libraryTestRenderRows(t, pendingScreen, width, 3)
		if pendingScreen.ResultScroll != nil {
			t.Errorf("pending list kept scroll state: %+v", pendingScreen.ResultScroll)
		}

		nameScreen := newScreen(0)
		libraryTestRenderRows(t, nameScreen, width, 3)
		nameScreen.Mode = LibrarySearchAuthors
		nameScreen.Results = LibrarySearchResult{Names: []string{"Author One"}}
		nameScreen.Selection = OpenList{Selected: 0}
		libraryTestRenderRows(t, nameScreen, width, 3)
		if nameScreen.ResultScroll != nil {
			t.Errorf("name list kept book scroll state: %+v", nameScreen.ResultScroll)
		}

		emptyScreen := newScreen(0)
		libraryTestRenderRows(t, emptyScreen, width, 3)
		emptyScreen.Results = LibrarySearchResult{}
		libraryTestRenderRows(t, emptyScreen, width, 3)
		if emptyScreen.ResultScroll != nil {
			t.Errorf("empty list kept scroll state: %+v", emptyScreen.ResultScroll)
		}
	})

	t.Run("stale queued callback cannot advance a new selection", func(t *testing.T) {
		screen := newScreen(0)
		rows := libraryTestRenderRows(t, screen, width, 3)
		stateA := libraryTestRequireScrollState(t, screen, entries[0], labels[0], bodyWidth, 0, "queued A initial")
		if stateA.Last <= 1 {
			t.Fatalf("fixture A must have an intermediate offset, last = %d", stateA.Last)
		}
		stateA.Advance()
		rows = libraryTestRenderRows(t, screen, width, 3)
		if stateA.Offset != 1 {
			t.Fatalf("state A offset = %d, want 1", stateA.Offset)
		}

		callbacks := make(chan func(), 1)
		screen.ScheduleResultScroll(func(apply func()) { callbacks <- apply })
		if screen.ResultScroll != stateA {
			t.Fatalf("schedule replaced active state")
		}
		applyA := receiveLibraryScreenEvent(t, callbacks)
		if applyA == nil {
			t.Fatal("missing queued result scroll callback")
		}
		if stateA.Offset != 1 {
			t.Fatalf("timer callback advanced state before queued update ran: offset=%d", stateA.Offset)
		}

		screen.Move(2)
		if screen.Selection.Selected != 2 {
			t.Fatalf("selection = %d, want 2", screen.Selection.Selected)
		}
		rows = libraryTestRenderRows(t, screen, width, 3)
		stateB := libraryTestRequireScrollState(t, screen, entries[2], labels[2], bodyWidth, 0, "new selection B")
		if stateB == stateA {
			t.Fatal("new selection reused stale scroll state")
		}
		beforeRows := slices.Clone(rows[2])
		applyA()
		if screen.ResultScroll != stateB {
			t.Fatalf("stale callback replaced active state: got %p want %p", screen.ResultScroll, stateB)
		}
		if stateB.Offset != 0 {
			t.Errorf("stale callback advanced new selection offset to %d", stateB.Offset)
		}
		if stateA.Offset != 1 {
			t.Errorf("stale callback advanced discarded state offset to %d", stateA.Offset)
		}
		if stateB.Timer != nil {
			t.Errorf("stale callback set new selection timer: %v", stateB.Timer)
		}
		rows = libraryTestRenderRows(t, screen, width, 3)
		libraryTestRequireCellRows(t, rows[2], beforeRows, "new selection after stale callback")

		stateB.Advance()
		rows = libraryTestRenderRows(t, screen, width, 3)
		if stateB.Offset != 1 {
			t.Fatalf("state B offset = %d, want 1", stateB.Offset)
		}
		callbacksB := make(chan func(), 1)
		screen.ScheduleResultScroll(func(apply func()) { callbacksB <- apply })
		applyB := receiveLibraryScreenEvent(t, callbacksB)
		if applyB == nil {
			t.Fatal("missing queued result scroll callback for B")
		}
		if stateB.Offset != 1 {
			t.Fatalf("timer callback advanced B before queued update ran: offset=%d", stateB.Offset)
		}
		applyB()
		if screen.ResultScroll != stateB || stateB.Offset != 2 || stateB.Timer != nil {
			t.Fatalf("queued update B state = same %t offset %d timer %v, want offset 2 and nil timer",
				screen.ResultScroll == stateB, stateB.Offset, stateB.Timer)
		}
		rows = libraryTestRenderRows(t, screen, width, 3)
		libraryTestRequireCellRows(t, rows[2],
			libraryTestBookRowCells(t, labels[2], true, 3, width, true, 2, theme), "queued update B rendered")
	})

	t.Run("close discards state and stops timer", func(t *testing.T) {
		screen := newScreen(0)
		libraryTestRenderRows(t, screen, width, 3)
		scroll := libraryTestRequireScrollState(t, screen, entries[0], labels[0], bodyWidth, 0, "before close")
		scroll.Advance()
		rows := libraryTestRenderRows(t, screen, width, 3)
		if scroll.Offset != 1 {
			t.Fatalf("offset = %d, want 1", scroll.Offset)
		}
		libraryTestRequireCellRows(t, rows[0],
			libraryTestBookRowCells(t, labels[0], true, 5, width, true, 1, theme), "before close selected row")
		timer := time.AfterFunc(time.Hour, func() {})
		scroll.Timer = timer
		r := AppPresenter{libraryScreen: screen}
		if err := terminalForTest(&r).closeLibraryScreen(nil); err != nil {
			t.Fatalf("closeLibraryScreen: %v", err)
		}
		if r.libraryScreen != nil {
			t.Fatalf("close left reader screen %+v", r.libraryScreen)
		}
		if screen.ResultScroll != nil {
			t.Errorf("close left result scroll state: %+v", screen.ResultScroll)
		}
		if timer.Stop() {
			t.Error("close left pending result scroll timer running")
		}
	})
}

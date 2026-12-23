package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"ader/internal/library"
)

var libraryRatingFaces = [...]string{":'(", ":-(", ":-/", ":-|", ":-)", ":-D"}
var libraryRatingColors = [...]int{203, 208, 178, 39, 112, 35}

func libraryRatingTestTheme(t *testing.T) Theme {
	t.Helper()
	theme := libraryLoadingTheme()
	normal := libraryCountAttrIndex(theme.FooterText)
	accent := libraryCountAttrIndex(theme.FocusColor)
	background := libraryCountAttrIndex(theme.FooterBackground)
	if normal == accent || normal == background || accent == background {
		t.Fatalf("rating test theme colors are not distinct: normal=%d accent=%d background=%d",
			normal, accent, background)
	}
	for score, color := range libraryRatingColors {
		if color == normal || color == accent || color == background {
			t.Fatalf("rating color for score %d (%d) collides with theme normal=%d accent=%d background=%d",
				score, color, normal, accent, background)
		}
	}
	if scrollTestNoRatingColor == normal || scrollTestNoRatingColor == accent || scrollTestNoRatingColor == background {
		t.Fatalf("no-rating color %d collides with theme normal=%d accent=%d background=%d",
			scrollTestNoRatingColor, normal, accent, background)
	}
	return theme
}

func writeLibraryRatingCatalog(t *testing.T, root, schema string, rows ...string) {
	t.Helper()
	entries := make([]tuiZipEntry, 0, 2)
	if schema != "" {
		entries = append(entries, tuiZipEntry{name: "structure.info", data: []byte(schema)})
	}
	entries = append(entries, tuiZipEntry{name: "catalog.inp", data: []byte(strings.Join(rows, "\n"))})
	writeTUIZipFile(t, filepath.Join(root, "catalog.inpx"), entries...)
}

func newLibraryRatingDirectory(t *testing.T, root string) *library.Directory {
	t.Helper()
	dir, err := library.NewDirectory(root)
	if err != nil {
		t.Fatalf("NewDirectory(%q): %v", root, err)
	}
	return dir
}

func libraryRatingEntryByTitle(t *testing.T, entries []library.Entry, title string) library.Entry {
	t.Helper()
	for _, entry := range entries {
		if entry.Metadata.Title == title {
			return entry
		}
	}
	t.Fatalf("entry with title %q not found in %+v", title, entries)
	return library.Entry{}
}

func libraryRatingAccentRuneIndices(label library.BookLabel) map[int]bool {
	indices := make(map[int]bool)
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
		runeStart := utf8.RuneCountInString(label.Text[:start])
		runeEnd := utf8.RuneCountInString(label.Text[:end])
		for index := runeStart; index < runeEnd; index++ {
			indices[index] = true
		}
	}
	return indices
}

func libraryRatingExpectedRowCells(
	t *testing.T,
	label library.BookLabel,
	present bool,
	score uint8,
	width int,
	selected bool,
	theme Theme,
) []libraryCountStyledCell {
	t.Helper()
	return libraryTestBookRowCells(t, label, present, score, width, selected, 0, theme)
}

func requireLibraryRatingStyledCell(
	t *testing.T,
	got, want libraryCountStyledCell,
	column int,
	description string,
) {
	t.Helper()
	if got != want {
		t.Errorf("%s column %d = %+v, want %+v", description, column, got, want)
	}
}

func requireLibraryRatingRow(
	t *testing.T,
	actual []libraryCountStyledCell,
	label library.BookLabel,
	present bool,
	score uint8,
	width int,
	selected bool,
	theme Theme,
	scrollbarRune rune,
	hasScrollbar bool,
	columns int,
	description string,
) {
	t.Helper()
	expected := libraryRatingExpectedRowCells(t, label, present, score, width, selected, theme)
	normal := libraryCountAttrIndex(theme.FooterText)
	background := libraryCountAttrIndex(theme.FooterBackground)

	if hasScrollbar {
		if len(actual) != columns {
			t.Fatalf("%s rendered %d cells, want %d with scrollbar", description, len(actual), columns)
		}
		if len(expected) > columns-1 {
			t.Fatalf("%s expected row has %d cells, exceeding %d content columns", description, len(expected), columns-1)
		}
		for column := range expected {
			requireLibraryRatingStyledCell(t, actual[column], expected[column], column, description)
		}
		for column := len(expected); column < columns-1; column++ {
			want := libraryCountStyledCell{ch: ' ', fg: normal, bg: background}
			requireLibraryRatingStyledCell(t, actual[column], want, column, description)
		}
		wantBar := libraryCountStyledCell{ch: scrollbarRune, fg: normal, bg: background}
		requireLibraryRatingStyledCell(t, actual[columns-1], wantBar, columns-1, description+" scrollbar")
	} else {
		if len(actual) != len(expected) {
			t.Fatalf("%s rendered %d cells, want %d: %+v", description, len(actual), len(expected), actual)
		}
		for column := range expected {
			requireLibraryRatingStyledCell(t, actual[column], expected[column], column, description)
		}
	}

	if len(actual) == 0 {
		t.Fatalf("%s rendered no cells", description)
	}
	margin := libraryCountStyledCell{ch: ' ', fg: normal, bg: background}
	requireLibraryRatingStyledCell(t, actual[0], margin, 0, description+" margin")

	prefixPresent := width >= scrollTestPrefixWidth+scrollTestMinBodyWidth
	if prefixPresent {
		if len(actual) < 1+scrollTestPrefixWidth {
			t.Fatalf("%s rendered %d cells, too short for fixed prefix", description, len(actual))
		}
		prefixColor := scrollTestNoRatingColor
		prefixText := "--- -"
		if present {
			if int(score) >= len(libraryRatingFaces) {
				t.Fatalf("unexpected score %d", score)
			}
			prefixColor = libraryRatingColors[score]
			prefixText = fmt.Sprintf("%s %c", libraryRatingFaces[score], '0'+score)
		}
		for offset, ch := range []rune(prefixText) {
			want := libraryCountStyledCell{ch: ch, fg: prefixColor, bg: background, reverse: selected}
			requireLibraryRatingStyledCell(t, actual[1+offset], want, 1+offset, description+" rating prefix")
		}
		for offset, ch := range []rune(" | ") {
			want := libraryCountStyledCell{ch: ch, fg: normal, bg: background, reverse: selected}
			requireLibraryRatingStyledCell(t, actual[6+offset], want, 6+offset, description+" separator")
		}
	} else {
		for column, cell := range actual {
			if cell.fg == scrollTestNoRatingColor {
				t.Errorf("%s column %d uses no-rating color without a rendered prefix: %+v",
					description, column, cell)
			}
			for ratingScore, color := range libraryRatingColors {
				if cell.fg == color {
					t.Errorf("%s column %d uses rating color %d for score %d without a rendered prefix: %+v",
						description, column, color, ratingScore, cell)
				}
			}
		}
	}

	contentLen := len(expected)
	if hasScrollbar {
		contentLen = columns - 1
	}
	if len(actual) < contentLen {
		t.Fatalf("%s rendered %d cells, want at least %d content cells", description, len(actual), contentLen)
	}
	for column := 1; column < contentLen; column++ {
		if actual[column].reverse != selected {
			t.Errorf("%s column %d reverse = %t, want %t: %+v",
				description, column, actual[column].reverse, selected, actual[column])
		}
	}
}

func trimLibraryRatingRows(rows [][]libraryCountStyledCell) [][]libraryCountStyledCell {
	end := len(rows)
	for end > 0 && len(rows[end-1]) == 0 {
		end--
	}
	return rows[:end]
}

func libraryRatingAccentedText(cells []libraryCountStyledCell, accent int) string {
	var text strings.Builder
	for _, cell := range cells {
		if cell.fg == accent {
			text.WriteRune(cell.ch)
		}
	}
	return text.String()
}

func TestTC04_LibraryBookResultRowRendersRatingsAndStyles(t *testing.T) {
	theme := libraryRatingTestTheme(t)
	const catalogSchema = "AUTHOR;TITLE;FILE;EXT;DEL;LIBRATE"
	rows := make([]string, 0, 7)
	titles := make([]string, 0, 7)
	for score := 0; score <= 5; score++ {
		author := fmt.Sprintf("Writer %d", score)
		if score == 2 {
			author = ""
		}
		title := fmt.Sprintf("Atlas Score %d", score)
		titles = append(titles, title)
		rows = append(rows, tuiINPXRow(author, title, fmt.Sprintf("score%d", score), "fb2", "0", strconv.Itoa(score)))
	}
	titles = append(titles, "Atlas Unrated")
	rows = append(rows, tuiINPXRow("Writer Plain", "Atlas Unrated", "unrated", "fb2", "0", ""))

	root := t.TempDir()
	writeLibraryRatingCatalog(t, root, catalogSchema, rows...)
	dir := newLibraryRatingDirectory(t, root)
	searched, _, err := dir.FindBooks(context.Background(), "Atlas", library.BookScopeAll, library.BookOrderSource)
	if err != nil {
		t.Fatalf("FindBooks(Atlas): %v", err)
	}
	if len(searched) != len(titles) {
		t.Fatalf("FindBooks(Atlas) returned %d entries, want %d: %+v", len(searched), len(titles), searched)
	}
	entries := make([]library.Entry, 0, len(titles))
	for _, title := range titles {
		entries = append(entries, libraryRatingEntryByTitle(t, searched, title))
	}

	type wantRating struct {
		present bool
		score   uint8
	}
	wantRatings := map[string]wantRating{
		"Atlas Score 0": {present: true, score: 0},
		"Atlas Score 1": {present: true, score: 1},
		"Atlas Score 2": {present: true, score: 2},
		"Atlas Score 3": {present: true, score: 3},
		"Atlas Score 4": {present: true, score: 4},
		"Atlas Score 5": {present: true, score: 5},
		"Atlas Unrated": {present: false},
	}

	cachedLabels := expectedBookLabels(t, "Atlas", library.BookScopeAll, entries)
	for index, label := range cachedLabels {
		if len(label.Matches) == 0 {
			t.Fatalf("cached label %d (%q) has no match spans for Atlas", index, label.Text)
		}
	}

	const contentWidth = 72
	for _, tc := range []struct {
		name   string
		cached bool
	}{
		{name: "cached match labels", cached: true},
		{name: "plain labels", cached: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			labels := make([]library.BookLabel, len(entries))
			screen := &LibrarySearchPresenter{
				Mode:      LibrarySearchAll,
				Query:     "Atlas",
				Order:     LibraryDefaultOrder,
				Results:   LibrarySearchResult{Books: entries, Total: len(entries)},
				Selection: OpenList{Selected: 0, Top: 0},
			}
			if tc.cached {
				copy(labels, cachedLabels)
				screen.Results.BookLabels = labels
			} else {
				for index, entry := range entries {
					labels[index] = library.BookLabel{Text: LibraryResultLabel(entry)}
				}
			}

			_, g := renderLibraryCountPaneView(t, screen, contentWidth+2, len(entries)+2)
			view, err := g.View(LibraryResultsView)
			if err != nil {
				t.Fatalf("results view: %v", err)
			}
			rendered := trimLibraryRatingRows(libraryCountViewStyledCells(t, view))
			if len(rendered) != len(entries) {
				t.Fatalf("rendered %d rows, want %d", len(rendered), len(entries))
			}
			for rowIndex, entry := range entries {
				location := fmt.Sprintf("row %d %q", rowIndex, entry.Metadata.Title)
				rating, ok := wantRatings[entry.Metadata.Title]
				if !ok {
					t.Fatalf("%s missing rating fixture mapping", location)
				}
				requireLibraryRatingRow(t, rendered[rowIndex], labels[rowIndex], rating.present, rating.score,
					contentWidth, rowIndex == 0, theme, 0, false, contentWidth+2, location)
				if rowIndex != 0 {
					for column, cell := range rendered[rowIndex] {
						if cell.reverse {
							t.Errorf("%s unselected column %d unexpectedly reverse: %+v", location, column, cell)
						}
					}
				}
			}
		})
	}

	t.Run("name-only results unchanged", func(t *testing.T) {
		const width = 40
		names := []string{"Atlas Writer", "Other Author"}
		screen := &LibrarySearchPresenter{
			Mode:      LibrarySearchAuthors,
			Query:     "atlas",
			Order:     LibraryDefaultOrder,
			Results:   LibrarySearchResult{Names: names, Total: len(names)},
			Selection: OpenList{Selected: 0, Top: 0},
		}
		_, g := renderLibraryCountPaneView(t, screen, width+2, len(names)+2)
		view, err := g.View(LibraryResultsView)
		if err != nil {
			t.Fatalf("results view: %v", err)
		}
		rendered := trimLibraryRatingRows(libraryCountViewStyledCells(t, view))
		if len(rendered) != len(names) {
			t.Fatalf("rendered %d name rows, want %d", len(rendered), len(names))
		}
		for rowIndex, name := range names {
			selected := rowIndex == 0
			raw := LibraryDisplayRow(DisplayOpenText(name), width, selected, theme.FooterText)
			expected := parseLibraryCountStyledLine(t, raw, theme.FooterText, theme.FooterBackground)
			if len(rendered[rowIndex]) != len(expected) {
				t.Fatalf("name row %d rendered %d cells, want %d: %+v",
					rowIndex, len(rendered[rowIndex]), len(expected), rendered[rowIndex])
			}
			for column := range expected {
				requireLibraryRatingStyledCell(t, rendered[rowIndex][column], expected[column], column,
					fmt.Sprintf("name row %d", rowIndex))
			}
		}
	})
}

func TestTC05_LibraryBookResultRowRatingWidthsSelectionAndLeaks(t *testing.T) {
	theme := libraryRatingTestTheme(t)
	const catalogSchema = "AUTHOR;TITLE;FILE;EXT;DEL;LIBRATE"
	root := t.TempDir()
	writeLibraryRatingCatalog(t, root, catalogSchema,
		tuiINPXRow("漢 Atlas Writer", "Long Title", "main", "fb2", "0", "5"),
		tuiINPXRow("After Writer", "Atlas After One", "after1", "fb2", "0", ""),
		tuiINPXRow("After Writer", "Atlas After Two", "after2", "fb2", "0", "2"),
		tuiINPXRow("After Writer", "Atlas After Three", "after3", "fb2", "0", "3"),
	)
	dir := newLibraryRatingDirectory(t, root)
	searched, _, err := dir.FindBooks(context.Background(), "Atlas", library.BookScopeAll, library.BookOrderSource)
	if err != nil {
		t.Fatalf("FindBooks(Atlas): %v", err)
	}
	if len(searched) != 4 {
		t.Fatalf("FindBooks(Atlas) returned %d entries, want 4: %+v", len(searched), searched)
	}
	entries := []library.Entry{
		libraryRatingEntryByTitle(t, searched, "Long Title"),
		libraryRatingEntryByTitle(t, searched, "Atlas After One"),
		libraryRatingEntryByTitle(t, searched, "Atlas After Two"),
		libraryRatingEntryByTitle(t, searched, "Atlas After Three"),
	}
	labels := expectedBookLabels(t, "Atlas", library.BookScopeAll, entries)
	if len(labels[0].Matches) == 0 {
		t.Fatalf("main label %q has no Atlas match spans", labels[0].Text)
	}
	if !strings.Contains(labels[0].Text, "漢") {
		t.Fatalf("main label %q does not contain a wide character", labels[0].Text)
	}
	normal := libraryCountAttrIndex(theme.FooterText)
	accent := libraryCountAttrIndex(theme.FocusColor)
	background := libraryCountAttrIndex(theme.FooterBackground)

	for _, tc := range []struct {
		name  string
		width int
	}{
		{name: "width 11", width: 11},
		{name: "width 12", width: 12},
		{name: "wider", width: 30},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const rows = 3
			columns := tc.width + 2
			screen := &LibrarySearchPresenter{
				Mode:    LibrarySearchAll,
				Query:   "Atlas",
				Order:   LibraryDefaultOrder,
				Results: LibrarySearchResult{Books: entries, Total: len(entries), BookLabels: labels},
				Selection: OpenList{
					Selected: 0,
					Top:      0,
				},
			}
			_, g := renderLibraryCountPaneView(t, screen, columns, rows)
			view, err := g.View(LibraryResultsView)
			if err != nil {
				t.Fatalf("results view: %v", err)
			}
			rendered := trimLibraryRatingRows(libraryCountViewStyledCells(t, view))
			if len(rendered) != rows {
				t.Fatalf("rendered %d rows, want %d", len(rendered), rows)
			}
			bar := DrawLibraryResultsScrollbar(rows, 0, len(entries))
			if len(bar) != rows {
				t.Fatalf("expected scrollbar rows = %d, want %d", len(bar), rows)
			}
			for rowIndex := 0; rowIndex < rows; rowIndex++ {
				barRunes := []rune(bar[rowIndex])
				if len(barRunes) != 1 {
					t.Fatalf("scrollbar row %d = %q, want one rune", rowIndex, bar[rowIndex])
				}
				present := true
				score := uint8(5)
				if rowIndex == 1 {
					present = false
					score = 0
				} else if rowIndex == 2 {
					score = 2
				}
				entry := entries[rowIndex]
				requireLibraryRatingRow(t, rendered[rowIndex], labels[rowIndex], present, score,
					tc.width, rowIndex == 0, theme, barRunes[0], true, columns,
					fmt.Sprintf("%s row %d %q", tc.name, rowIndex, entry.Metadata.Title))
				if rowIndex == 1 {
					for column, cell := range rendered[rowIndex] {
						if cell.reverse {
							t.Errorf("%s following row column %d inherited reverse: %+v", tc.name, column, cell)
						}
					}
				}
			}

			mainRow := rendered[0]
			followingRow := rendered[1]
			for column, cell := range followingRow[:columns-1] {
				if cell.fg != normal && cell.fg != accent && cell.fg != scrollTestNoRatingColor {
					t.Errorf("%s following row column %d foreground = %d, want normal=%d accent=%d or placeholder=%d: %+v",
						tc.name, column, cell.fg, normal, accent, scrollTestNoRatingColor, cell)
				}
				if cell.bg != background {
					t.Errorf("%s following row column %d background = %d, want %d",
						tc.name, column, cell.bg, background)
				}
			}
			barCell := followingRow[columns-1]
			if barCell.ch != []rune(bar[1])[0] || barCell.fg != normal || barCell.bg != background || barCell.reverse {
				t.Errorf("%s following row scrollbar cell = %+v, want normal bar %q", tc.name, barCell, bar[1])
			}
			for _, cell := range mainRow {
				if cell.bg != background {
					t.Errorf("%s selected row background = %d, want %d", tc.name, cell.bg, background)
				}
			}
			for column := 1; column <= tc.width; column++ {
				if !mainRow[column].reverse {
					t.Errorf("%s selected row column %d lost reverse: %+v", tc.name, column, mainRow[column])
				}
			}
			if mainRow[0].reverse {
				t.Errorf("%s selected row margin unexpectedly reverse: %+v", tc.name, mainRow[0])
			}

			switch tc.width {
			case 11:
				if len(mainRow) < 2 || mainRow[1].ch != '漢' {
					t.Errorf("width 11 rating prefix was rendered before label; column 1 = %q, want 漢", mainRow[1].ch)
				}
				for column, cell := range mainRow {
					if cell.fg == libraryRatingColors[5] || cell.fg == scrollTestNoRatingColor {
						t.Errorf("width 11 row column %d leaked prefix color without a prefix: %+v", column, cell)
					}
				}
				if got := libraryRatingAccentedText(mainRow, accent); got != "Atlas" {
					t.Errorf("width 11 accented text = %q, want Atlas at full label width", got)
				}
			case 12:
				body := mainRow[1+scrollTestPrefixWidth : 1+tc.width]
				var bodyText strings.Builder
				for _, cell := range body {
					bodyText.WriteRune(cell.ch)
				}
				if !strings.ContainsRune(strings.ReplaceAll(bodyText.String(), " ", ""), '漢') {
					t.Errorf("width 12 body %q missing wide character", bodyText.String())
				}
				if !strings.Contains(bodyText.String(), "…") {
					t.Errorf("width 12 body %q missing original ellipsis", bodyText.String())
				}
				if strings.Contains(bodyText.String(), "Atlas") {
					t.Errorf("width 12 body %q unexpectedly kept clipped match", bodyText.String())
				}
				for column, cell := range mainRow {
					if cell.fg == accent {
						t.Errorf("width 12 row column %d used accent for clipped match: %+v", column, cell)
					}
				}
			default:
				if got := libraryRatingAccentedText(mainRow, accent); got != "Atlas" {
					t.Errorf("wider row accented text = %q, want Atlas", got)
				}
				bodyText := strings.Builder{}
				for _, cell := range mainRow[1+scrollTestPrefixWidth : 1+tc.width] {
					bodyText.WriteRune(cell.ch)
				}
				if !strings.Contains(bodyText.String(), "漢") {
					t.Errorf("wider body %q missing wide character", bodyText.String())
				}
				if !strings.Contains(bodyText.String(), "…") {
					t.Errorf("wider body %q missing ellipsis", bodyText.String())
				}
				if got := libraryRatingAccentedText(mainRow, libraryRatingColors[5]); got != ":-D 5" {
					t.Errorf("wider rating prefix text = %q, want :-D 5", got)
				}
			}
		})
	}
}

//go:build linux

package tui

import (
	"errors"
	"os"
	"slices"
	"testing"
	"time"
	"unicode/utf8"

	"ader/internal/book"
	"ader/internal/library"

	"github.com/jroimartin/gocui"
	"github.com/nsf/termbox-go"
)

const libraryMatchRealGUIEnv = "ADER_TUI_LIBRARY_MATCH_REAL_GUI"

func TestTC04_LibraryMatchRealGUIPaneColors(t *testing.T) {
	if os.Getenv(libraryMatchRealGUIEnv) == "1" {
		testLibraryMatchRealGUIPaneColors(t)
		return
	}
	runRealGUITest(t, "TestTC04_LibraryMatchRealGUIPaneColors", 80, 24,
		[]string{libraryMatchRealGUIEnv + "=1"}, false)
}

type libraryMatchPaneCell struct {
	ch     rune
	fg, bg termbox.Attribute
}

type libraryMatchPaneSample struct {
	ok   bool
	rows [][]libraryMatchPaneCell
}

func libraryMatchPaneBaseFG(fg termbox.Attribute) termbox.Attribute {
	return fg &^ (termbox.AttrBold | termbox.AttrBlink | termbox.AttrHidden | termbox.AttrDim |
		termbox.AttrUnderline | termbox.AttrCursive | termbox.AttrReverse)
}

func sampleLibraryMatchPane(g *gocui.Gui) libraryMatchPaneSample {
	width, height := termbox.Size()
	if width <= 0 || height <= 0 {
		return libraryMatchPaneSample{}
	}
	x0, y0, x1, y1, err := g.ViewPosition(LibraryResultsView)
	if err != nil {
		return libraryMatchPaneSample{}
	}
	columns, rows := x1-x0-1, y1-y0-1
	if columns <= 0 || rows <= 0 {
		return libraryMatchPaneSample{}
	}
	buffer := termbox.CellBuffer()
	if len(buffer) < width*height {
		return libraryMatchPaneSample{}
	}
	sample := libraryMatchPaneSample{ok: true, rows: make([][]libraryMatchPaneCell, rows)}
	for row := 0; row < rows; row++ {
		y := y0 + 1 + row
		if y < 0 || y >= height {
			return libraryMatchPaneSample{}
		}
		cells := make([]libraryMatchPaneCell, columns)
		for column := 0; column < columns; column++ {
			x := x0 + 1 + column
			if x < 0 || x >= width {
				return libraryMatchPaneSample{}
			}
			cell := buffer[y*width+x]
			cells[column] = libraryMatchPaneCell{ch: cell.Ch, fg: cell.Fg, bg: cell.Bg}
		}
		sample.rows[row] = cells
	}
	return sample
}

func libraryMatchPaneAccentRunes(label library.BookLabel) map[int]bool {
	accents := make(map[int]bool)
	for _, span := range label.Matches {
		if span.Start < 0 || span.End > len(label.Text) || span.Start >= span.End {
			continue
		}
		start := utf8.RuneCountInString(label.Text[:span.Start])
		end := utf8.RuneCountInString(label.Text[:span.End])
		for index := start; index < end; index++ {
			accents[index] = true
		}
	}
	return accents
}

func libraryMatchPaneContentWidth(t *testing.T, sample libraryMatchPaneSample) int {
	t.Helper()
	if !sample.ok || len(sample.rows) == 0 || len(sample.rows[0]) == 0 {
		t.Fatal("rendered pane sample is empty")
	}
	columns := len(sample.rows[0])
	if columns <= 2 {
		t.Fatalf("rendered pane columns = %d, want content width", columns)
	}
	return columns - 2
}

func libraryMatchPaneSelection(screen *LibrarySearchPresenter, count int) int {
	if count <= 0 {
		return -1
	}
	return max(0, min(screen.Selection.Selected, count-1))
}

func requireLibraryMatchPaneRows(
	t *testing.T,
	sample libraryMatchPaneSample,
	labels []library.BookLabel,
	selected int,
	theme Theme,
	contentWidth int,
	description string,
) {
	t.Helper()
	if !sample.ok {
		t.Fatalf("%s: no rendered pane cell sample", description)
	}
	if len(sample.rows) < len(labels) {
		t.Fatalf("%s: sampled %d pane rows, want at least %d", description, len(sample.rows), len(labels))
	}
	for row, label := range labels {
		selectedRow := row == selected
		want := []rune(" " + expectedLibraryRowText(label.Text, contentWidth, selectedRow))
		cells := sample.rows[row]
		if len(cells) < len(want) {
			t.Fatalf("%s: row %d has %d cells, want at least %d for %q",
				description, row, len(cells), len(want), string(want))
		}
		accents := libraryMatchPaneAccentRunes(label)
		for column, wantRune := range want {
			cell := cells[column]
			if cell.ch != wantRune {
				t.Errorf("%s: row %d column %d rune = %q, want %q (row=%q)",
					description, row, column, cell.ch, wantRune, string(want))
			}
			wantFG := termbox.Attribute(theme.FooterText)
			wantReverse := false
			if column > 0 {
				if accents[column-1] {
					wantFG = termbox.Attribute(theme.FocusColor)
				}
				wantReverse = selectedRow
			}
			if got := libraryMatchPaneBaseFG(cell.fg); got != wantFG {
				t.Errorf("%s: row %d column %d (%q) foreground = %d, want %d",
					description, row, column, cell.ch, got, wantFG)
			}
			if got := cell.fg&termbox.AttrReverse != 0; got != wantReverse {
				t.Errorf("%s: row %d column %d (%q) reverse = %t, want %t",
					description, row, column, cell.ch, got, wantReverse)
			}
			if cell.bg != termbox.Attribute(theme.FooterBackground) {
				t.Errorf("%s: row %d column %d (%q) background = %d, want %d",
					description, row, column, cell.ch, cell.bg, theme.FooterBackground)
			}
		}
	}
}

func requireLibraryMatchPaneBookRows(
	t *testing.T,
	sample libraryMatchPaneSample,
	entries []library.Entry,
	labels []library.BookLabel,
	selected int,
	theme Theme,
	contentWidth int,
	description string,
) {
	t.Helper()
	if !sample.ok {
		t.Fatalf("%s: no rendered pane cell sample", description)
	}
	if len(sample.rows) < len(labels) {
		t.Fatalf("%s: sampled %d pane rows, want at least %d", description, len(sample.rows), len(labels))
	}
	if len(entries) != len(labels) {
		t.Fatalf("%s: fixture has %d entries but %d labels", description, len(entries), len(labels))
	}
	for row, label := range labels {
		entry := entries[row]
		score, present := entry.LibraryRating()
		selectedRow := row == selected
		expected := libraryTestBookRowCells(t, label, present, score, contentWidth, selectedRow, 0, theme)
		cells := sample.rows[row]
		if len(cells) < len(expected) {
			t.Fatalf("%s: row %d has %d cells, want at least %d for %q",
				description, row, len(cells), len(expected), label.Text)
		}
		for column, want := range expected {
			cell := cells[column]
			if cell.ch != want.ch {
				t.Errorf("%s: row %d column %d rune = %q, want %q (row=%q)",
					description, row, column, cell.ch, want.ch, label.Text)
			}
			wantFG := termbox.Attribute(want.fg + 1)
			if got := libraryMatchPaneBaseFG(cell.fg); got != wantFG {
				t.Errorf("%s: row %d column %d (%q) foreground = %d, want %d",
					description, row, column, cell.ch, got, wantFG)
			}
			if got := cell.fg&termbox.AttrReverse != 0; got != want.reverse {
				t.Errorf("%s: row %d column %d (%q) reverse = %t, want %t",
					description, row, column, cell.ch, got, want.reverse)
			}
			if wantBG := termbox.Attribute(want.bg + 1); cell.bg != wantBG {
				t.Errorf("%s: row %d column %d (%q) background = %d, want %d",
					description, row, column, cell.ch, cell.bg, wantBG)
			}
		}
	}
}

func testLibraryMatchRealGUIPaneColors(t *testing.T) {
	theme := libraryLoadingTheme()
	normal, accent := theme.FooterText, theme.FocusColor
	if normal == gocui.ColorDefault || accent == gocui.ColorDefault || normal == accent {
		t.Fatalf("theme colors are not distinct: normal=%d accent=%d", normal, accent)
	}

	atlasEntries := []library.Entry{
		{
			ID:       library.EntryID{Source: "stub", Key: "atlas-author.fb2"},
			Metadata: book.Metadata{Authors: []string{"Atlas Writer"}, Title: "Short Book"},
		},
		{
			ID:       library.EntryID{Source: "stub", Key: "atlas-title.fb2"},
			Metadata: book.Metadata{Authors: []string{"Other Writer"}, Title: "Atlas Story"},
		},
	}
	groupEntries := []library.Entry{
		{
			ID: library.EntryID{Source: "stub", Key: "group-b.fb2"},
			Metadata: book.Metadata{
				Authors: []string{"Atlas Writer", "Другой Автор"},
				Series:  "Atlas Series",
				Title:   "Atlas Title B",
			},
		},
		{
			ID: library.EntryID{Source: "stub", Key: "group-a.fb2"},
			Metadata: book.Metadata{
				Authors: []string{"Other Author", "Atlas Writer"},
				Title:   "Other Title A",
			},
		},
	}
	names := []string{"Atlas Writer", "Other Author"}

	source, stub := newMatchWorkflowSource()
	enqueue, callbacks := librarySortCallbacks()
	screen := &LibrarySearchPresenter{
		Source: stub,
		Mode:   LibrarySearchAll,
		Order:  LibraryDefaultOrder,
		Query:  "atlas",
	}
	defer screen.CancelSearch()

	const (
		paneX      = 2
		paneY      = 2
		paneWidth  = 60
		paneHeight = 12
	)
	g, err := gocui.NewGui(gocui.Output256)
	if err != nil {
		t.Fatalf("gocui.NewGui: %v", err)
	}
	defer g.Close()

	var renderVersion uint64
	lastRendered := ^uint64(0)
	rendered := make(chan uint64, 64)
	g.SetManagerFunc(func(g *gocui.Gui) error {
		if err := DrawLibraryResultsPane(g, theme, screen, paneX, paneY, paneWidth, paneHeight); err != nil {
			return err
		}
		if renderVersion != lastRendered {
			rendered <- renderVersion
			lastRendered = renderVersion
		}
		return nil
	})
	loop := startRealGUILoop(g)
	defer func() {
		stopErr := loop.stop(g)
		if stopErr != nil && !errors.Is(stopErr, gocui.ErrQuit) {
			t.Errorf("stop MainLoop: %v", stopErr)
		}
	}()

	waitRendered := func(label string, want uint64) {
		t.Helper()
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		for {
			select {
			case got := <-rendered:
				if got >= want {
					return
				}
			case <-loop.done:
				t.Fatalf("%s: MainLoop stopped unexpectedly: %v", label, loop.err)
			case <-timer.C:
				t.Fatalf("%s: timed out waiting for GUI render version %d", label, want)
			}
		}
	}
	apply := func(label string, action func()) {
		t.Helper()
		want := realGUIUpdate(t, g, loop, label, func() uint64 {
			action()
			renderVersion++
			return renderVersion
		})
		waitRendered(label, want)
	}
	sample := func(label string) libraryMatchPaneSample {
		t.Helper()
		return realGUIUpdate(t, g, loop, label, func() libraryMatchPaneSample {
			return sampleLibraryMatchPane(g)
		})
	}

	apply("request atlas books", func() {
		screen.RequestSearch(0, library.EntryID{}, enqueue)
	})
	source.expectCall(t, "books", "atlas", library.BookScopeAll, LibraryDefaultOrder)
	source.reply(t, matchWorkflowReply{books: atlasEntries})
	applyAtlas := receiveLibraryScreenEvent(t, callbacks)
	apply("apply atlas books", applyAtlas)
	if screen.Pending || screen.Results.Err != nil {
		t.Fatalf("atlas applied pending=%t err=%v", screen.Pending, screen.Results.Err)
	}
	requireWorkflowBooks(t, screen.Results.Books, atlasEntries, "atlas")
	wantAtlas := expectedBookLabels(t, "atlas", library.BookScopeAll, atlasEntries)
	requireWorkflowLabels(t, screen.Results.BookLabels, wantAtlas, "atlas")
	requireWorkflowHighlightTexts(t, wantAtlas[0], "Atlas")
	requireWorkflowHighlightTexts(t, wantAtlas[1], "Atlas")
	pane := sample("atlas rendered")
	contentWidth := libraryMatchPaneContentWidth(t, pane)
	if contentWidth != 56 {
		t.Fatalf("pane content width = %d, want 56", contentWidth)
	}
	requireLibraryMatchPaneBookRows(t, pane, atlasEntries, wantAtlas, libraryMatchPaneSelection(screen, len(atlasEntries)),
		theme, contentWidth, "atlas rendered")

	// An order change creates a callback that becomes stale when another order is requested.
	apply("request title order", func() {
		screen.ApplySortOrder(library.BookOrderTitle, enqueue)
	})
	source.expectCall(t, "books", "atlas", library.BookScopeAll, library.BookOrderTitle)
	source.reply(t, matchWorkflowReply{books: atlasEntries})
	applyTitleOrder := receiveLibraryScreenEvent(t, callbacks)

	apply("request series order", func() {
		screen.ApplySortOrder(library.BookOrderSeries, enqueue)
	})
	source.expectCall(t, "books", "atlas", library.BookScopeAll, library.BookOrderSeries)
	seriesEntries := []library.Entry{atlasEntries[1], atlasEntries[0]}
	source.reply(t, matchWorkflowReply{books: seriesEntries})
	applySeriesOrder := receiveLibraryScreenEvent(t, callbacks)

	apply("apply stale title order", applyTitleOrder)
	if !screen.Pending || len(screen.Results.Books) != 0 || len(screen.Results.BookLabels) != 0 {
		t.Fatalf("stale title callback changed pending=%t results=%+v", screen.Pending, screen.Results)
	}
	apply("apply series order", applySeriesOrder)
	requireWorkflowBooks(t, screen.Results.Books, seriesEntries, "series order")
	wantSeries := expectedBookLabels(t, "atlas", library.BookScopeAll, seriesEntries)
	requireWorkflowLabels(t, screen.Results.BookLabels, wantSeries, "series order")
	pane = sample("series order rendered")
	contentWidth = libraryMatchPaneContentWidth(t, pane)
	requireLibraryMatchPaneBookRows(t, pane, seriesEntries, wantSeries, libraryMatchPaneSelection(screen, len(seriesEntries)),
		theme, contentWidth, "series order rendered")

	apply("reapply stale title order", applyTitleOrder)
	requireWorkflowBooks(t, screen.Results.Books, seriesEntries, "after stale title callback")
	requireWorkflowLabels(t, screen.Results.BookLabels, wantSeries, "after stale title callback")
	pane = sample("stale title rejected rendered")
	requireLibraryMatchPaneBookRows(t, pane, seriesEntries, wantSeries, libraryMatchPaneSelection(screen, len(seriesEntries)),
		theme, contentWidth, "stale title rejected rendered")

	// A book callback canceled by a mode switch must not replace or color the name list.
	apply("request author order for stale callback", func() {
		screen.ApplySortOrder(LibraryDefaultOrder, enqueue)
	})
	source.expectCall(t, "books", "atlas", library.BookScopeAll, LibraryDefaultOrder)
	source.reply(t, matchWorkflowReply{books: atlasEntries})
	staleBook := receiveLibraryScreenEvent(t, callbacks)

	apply("switch to authors", func() {
		screen.SwitchMode(1)
	})
	if screen.Mode != LibrarySearchAuthors || len(screen.Results.Books) != 0 || len(screen.Results.Names) != 0 {
		t.Fatalf("switch to authors left mode=%v results=%+v", screen.Mode, screen.Results)
	}
	apply("request author names", func() {
		screen.RequestSearch(0, library.EntryID{}, enqueue)
	})
	source.expectCall(t, "authors", "atlas", library.BookScopeAll, library.BookOrderSource)
	source.reply(t, matchWorkflowReply{names: names})
	applyNames := receiveLibraryScreenEvent(t, callbacks)
	apply("apply author names", applyNames)
	if screen.Pending || !slices.Equal(screen.Results.Names, names) || len(screen.Results.Books) != 0 ||
		len(screen.Results.BookLabels) != 0 {
		t.Fatalf("author names result = %+v pending=%t, want plain names and no annotations",
			screen.Results, screen.Pending)
	}
	nameLabels := make([]library.BookLabel, len(names))
	for index, name := range names {
		nameLabels[index] = library.BookLabel{Text: DisplayOpenText(name)}
	}
	pane = sample("author names rendered")
	requireLibraryMatchPaneRows(t, pane, nameLabels, libraryMatchPaneSelection(screen, len(names)),
		theme, contentWidth, "author names rendered")

	apply("apply stale book callback", staleBook)
	if screen.Pending || screen.Mode != LibrarySearchAuthors || !slices.Equal(screen.Results.Names, names) ||
		len(screen.Results.Books) != 0 || len(screen.Results.BookLabels) != 0 {
		t.Fatalf("stale book callback changed name results: pending=%t mode=%v results=%+v",
			screen.Pending, screen.Mode, screen.Results)
	}
	pane = sample("stale book callback rejected rendered")
	requireLibraryMatchPaneRows(t, pane, nameLabels, libraryMatchPaneSelection(screen, len(names)),
		theme, contentWidth, "stale book callback rejected rendered")

	apply("open author group", func() {
		screen.OpenGroup(enqueue)
	})
	source.expectCall(t, "books", "Atlas Writer", library.BookScopeAuthor, LibraryDefaultOrder)
	source.reply(t, matchWorkflowReply{books: groupEntries})
	applyGroup := receiveLibraryScreenEvent(t, callbacks)
	apply("apply author group", applyGroup)
	if screen.Group == nil || screen.Group.Name != "Atlas Writer" ||
		screen.Group.Scope != library.BookScopeAuthor || screen.Mode != LibrarySearchAll ||
		screen.Query != "" || screen.ResultsFocused || screen.Pending || screen.Results.Err != nil {
		t.Fatalf("group applied group=%+v mode=%v query=%q focused=%t pending=%t err=%v",
			screen.Group, screen.Mode, screen.Query, screen.ResultsFocused, screen.Pending, screen.Results.Err)
	}
	if len(screen.Results.BookLabels) != 0 {
		t.Fatalf("group result carries %d batch book labels, want none", len(screen.Results.BookLabels))
	}
	requireWorkflowBooks(t, screen.Results.Books, groupEntries, "group")
	plainLabels := make([]library.BookLabel, len(groupEntries))
	for index, entry := range groupEntries {
		plainLabels[index] = library.BookLabel{Text: LibraryResultLabel(entry)}
	}
	pane = sample("group entry rendered")
	requireLibraryMatchPaneBookRows(t, pane, groupEntries, plainLabels, libraryMatchPaneSelection(screen, len(groupEntries)),
		theme, contentWidth, "group entry rendered")

	apply("filter group", func() {
		replaceWorkflowQuery(t, screen, "title")
		screen.RequestSearch(0, library.EntryID{}, enqueue)
	})
	source.expectGroupCall(t, "title", "Atlas Writer", library.BookScopeAuthor, LibraryDefaultOrder)
	source.reply(t, matchWorkflowReply{books: groupEntries})
	applyGroupFilter := receiveLibraryScreenEvent(t, callbacks)
	apply("apply group filter", applyGroupFilter)
	wantGroup := expectedBookLabels(t, "title", library.BookScopeAll, groupEntries)
	requireWorkflowLabels(t, screen.Results.BookLabels, wantGroup, "group filter")
	for index, label := range screen.Results.BookLabels {
		if len(label.Matches) == 0 {
			t.Fatalf("group all-field label %d = %+v, want title match across searchable fields", index, label)
		}
	}
	pane = sample("group filter rendered")
	requireLibraryMatchPaneBookRows(t, pane, groupEntries, wantGroup, libraryMatchPaneSelection(screen, len(groupEntries)),
		theme, contentWidth, "group filter rendered")

	// Filtered group resorts keep All-field highlights and reject the stale order callback.
	apply("request group title order", func() {
		screen.ApplySortOrder(library.BookOrderTitle, enqueue)
	})
	source.expectGroupCall(t, "title", "Atlas Writer", library.BookScopeAuthor, library.BookOrderTitle)
	source.reply(t, matchWorkflowReply{books: groupEntries})
	applyGroupTitle := receiveLibraryScreenEvent(t, callbacks)

	apply("request group series order", func() {
		screen.ApplySortOrder(library.BookOrderSeries, enqueue)
	})
	source.expectGroupCall(t, "title", "Atlas Writer", library.BookScopeAuthor, library.BookOrderSeries)
	finalEntries := []library.Entry{groupEntries[1], groupEntries[0]}
	source.reply(t, matchWorkflowReply{books: finalEntries})
	applyGroupSeries := receiveLibraryScreenEvent(t, callbacks)

	apply("apply stale group title order", applyGroupTitle)
	if !screen.Pending || len(screen.Results.Books) != 0 || len(screen.Results.BookLabels) != 0 {
		t.Fatalf("stale group title callback changed pending=%t results=%+v", screen.Pending, screen.Results)
	}
	apply("apply group series order", applyGroupSeries)
	requireWorkflowBooks(t, screen.Results.Books, finalEntries, "group resort")
	wantFinal := expectedBookLabels(t, "title", library.BookScopeAll, finalEntries)
	requireWorkflowLabels(t, screen.Results.BookLabels, wantFinal, "group resort")
	pane = sample("group resort rendered")
	requireLibraryMatchPaneBookRows(t, pane, finalEntries, wantFinal, libraryMatchPaneSelection(screen, len(finalEntries)),
		theme, contentWidth, "group resort rendered")

	apply("reapply stale group title order", applyGroupTitle)
	requireWorkflowBooks(t, screen.Results.Books, finalEntries, "group after stale title callback")
	if screen.Group == nil || screen.Group.Name != "Atlas Writer" ||
		screen.Group.Scope != library.BookScopeAuthor || screen.Mode != LibrarySearchAll || screen.Query != "title" {
		t.Fatalf("group state after stale callback: group=%+v mode=%v query=%q", screen.Group, screen.Mode, screen.Query)
	}
	requireWorkflowLabels(t, screen.Results.BookLabels, wantFinal, "group after stale title callback")
	pane = sample("stale group title rejected rendered")
	requireLibraryMatchPaneBookRows(t, pane, finalEntries, wantFinal, libraryMatchPaneSelection(screen, len(finalEntries)),
		theme, contentWidth, "stale group title rejected rendered")
}

//go:build linux

package tui

import (
	"errors"
	"os"
	"strings"
	"testing"

	"ader/internal/library"

	"github.com/jroimartin/gocui"
	"github.com/nsf/termbox-go"
)

const libraryResultRatingRealGUIEnv = "ADER_TUI_LIBRARY_RESULT_RATING_REAL_GUI"

func TestTC06_LibraryResultRatingRealGUICells(t *testing.T) {
	if os.Getenv(libraryResultRatingRealGUIEnv) == "1" {
		testLibraryResultRatingRealGUICells(t)
		return
	}
	runRealGUITest(t, "TestTC06_LibraryResultRatingRealGUICells", 80, 24,
		[]string{libraryResultRatingRealGUIEnv + "=1"}, false)
}

func libraryRatingPaneText(sample libraryMatchPaneSample) string {
	if !sample.ok {
		return ""
	}
	var text strings.Builder
	for _, row := range sample.rows {
		for _, cell := range row {
			if cell.ch == 0 {
				text.WriteByte(' ')
			} else {
				text.WriteRune(cell.ch)
			}
		}
		text.WriteByte('\n')
	}
	return text.String()
}

func testLibraryResultRatingRealGUICells(t *testing.T) {
	theme := libraryRatingTestTheme(t)
	const schema = "AUTHOR;TITLE;FILE;EXT;DEL;LIBRATE"
	root := t.TempDir()
	writeLibraryRatingCatalog(t, root, schema,
		tuiINPXRow("Real Writer", "Signal Rated", "rated", "fb2", "0", "5"),
		tuiINPXRow("Other Writer", "Signal Unrated", "unrated", "fb2", "0", ""),
	)
	dir := newLibraryRatingDirectory(t, root)
	screen := &LibrarySearchPresenter{
		Source: dir,
		Mode:   LibrarySearchAll,
		Query:  "Signal",
		Order:  LibraryDefaultOrder,
	}
	t.Cleanup(screen.CancelSearch)
	callbacks := make(chan func(), 1)
	screen.RequestSearch(0, library.EntryID{}, func(apply func()) { callbacks <- apply })
	apply := receiveLibraryScreenEvent(t, callbacks)
	apply()
	if screen.Pending || screen.Results.Err != nil {
		t.Fatalf("Screen search pending=%t err=%v", screen.Pending, screen.Results.Err)
	}
	if len(screen.Results.Books) != 2 {
		t.Fatalf("Screen books = %+v, want two INPX entries", screen.Results.Books)
	}
	if len(screen.Results.BookLabels) != len(screen.Results.Books) {
		t.Fatalf("Screen labels = %d, want %d", len(screen.Results.BookLabels), len(screen.Results.Books))
	}
	ratedIndex, unratedIndex := -1, -1
	for index, entry := range screen.Results.Books {
		switch entry.Metadata.Title {
		case "Signal Rated":
			ratedIndex = index
		case "Signal Unrated":
			unratedIndex = index
		}
	}
	if ratedIndex < 0 || unratedIndex < 0 {
		t.Fatalf("Screen books %+v missing rated or unrated fixture entry", screen.Results.Books)
	}
	screen.Selection = OpenList{Selected: ratedIndex, Top: 0}

	g, err := gocui.NewGui(gocui.Output256)
	if err != nil {
		t.Fatalf("gocui.NewGui: %v", err)
	}
	defer g.Close()

	const (
		paneX      = 2
		paneY      = 2
		paneWidth  = 60
		paneHeight = 12
	)
	g.SetManagerFunc(func(g *gocui.Gui) error {
		return DrawLibraryResultsPane(g, theme, screen, paneX, paneY, paneWidth, paneHeight)
	})
	loop := startRealGUILoop(g)
	defer func() {
		stopErr := loop.stop(g)
		if stopErr != nil && !errors.Is(stopErr, gocui.ErrQuit) {
			t.Errorf("stop MainLoop: %v", stopErr)
		}
	}()
	waitRealGUI(t, g, loop, "rating results painted", func() bool {
		text := libraryRatingPaneText(sampleLibraryMatchPane(g))
		return strings.Contains(text, "Signal Rated") && strings.Contains(text, "Signal Unrated")
	})
	sample := realGUIUpdate(t, g, loop, "sample rating pane", func() libraryMatchPaneSample {
		return sampleLibraryMatchPane(g)
	})
	if !sample.ok {
		t.Fatal("real GUI pane sample unavailable")
	}
	contentWidth := libraryMatchPaneContentWidth(t, sample)
	if contentWidth < 20 {
		t.Fatalf("pane content width = %d, want roomy width", contentWidth)
	}

	normalFG := termbox.Attribute(theme.FooterText)
	accentFG := termbox.Attribute(theme.FocusColor)
	background := termbox.Attribute(theme.FooterBackground)
	ratingFG := termbox.Attribute(libraryRatingColors[5] + 1)
	noRatingFG := termbox.Attribute(scrollTestNoRatingColor + 1)

	requireCell := func(description string, cell libraryMatchPaneCell, column int, wantCh rune,
		wantFG termbox.Attribute, wantReverse bool) {
		t.Helper()
		if cell.ch != wantCh {
			t.Errorf("%s column %d rune = %q, want %q", description, column, cell.ch, wantCh)
		}
		if got := libraryMatchPaneBaseFG(cell.fg); got != wantFG {
			t.Errorf("%s column %d (%q) foreground = %d, want %d", description, column, cell.ch, got, wantFG)
		}
		if got := cell.fg&termbox.AttrReverse != 0; got != wantReverse {
			t.Errorf("%s column %d (%q) reverse = %t, want %t", description, column, cell.ch, got, wantReverse)
		}
		if cell.bg != background {
			t.Errorf("%s column %d (%q) background = %d, want %d",
				description, column, cell.ch, cell.bg, background)
		}
	}

	checkLabel := func(description string, cells []libraryMatchPaneCell, startColumn int, label library.BookLabel, selected bool) {
		t.Helper()
		display := LibraryDisplayText(DisplayOpenText(label.Text))
		if label.Text != display {
			t.Fatalf("%s label %q was sanitized to %q, test fixture must be simple text", description, label.Text, display)
		}
		accents := libraryRatingAccentRuneIndices(label)
		var accented strings.Builder
		for index, ch := range []rune(display) {
			column := startColumn + index
			if column >= len(cells) {
				t.Fatalf("%s label truncated at column %d (%q)", description, column, ch)
			}
			wantFG := normalFG
			if accents[index] {
				wantFG = accentFG
				accented.WriteRune(ch)
			}
			requireCell(description, cells[column], column, ch, wantFG, selected)
		}
		if got := accented.String(); got != "Signal" {
			t.Errorf("%s accented label text = %q, want Signal", description, got)
		}
	}

	ratedSelected := ratedIndex == screen.Selection.Selected
	unratedSelected := unratedIndex == screen.Selection.Selected
	ratedRow := sample.rows[ratedIndex]
	unratedRow := sample.rows[unratedIndex]
	if len(ratedRow) <= contentWidth || len(unratedRow) <= contentWidth {
		t.Fatal("sampled rows are narrower than pane content width")
	}

	// Rated row: plain margin, colored prefix with reverse on selection, ordinary separator, label with accent only on Signal.
	requireCell("rated row margin", ratedRow[0], 0, ' ', normalFG, false)
	faceRunes := []rune(libraryRatingFaces[5])
	for offset, ch := range faceRunes {
		requireCell("rated row face", ratedRow[1+offset], 1+offset, ch, ratingFG, ratedSelected)
	}
	requireCell("rated row face space", ratedRow[4], 4, ' ', ratingFG, ratedSelected)
	requireCell("rated row digit", ratedRow[5], 5, '5', ratingFG, ratedSelected)
	requireCell("rated row separator left", ratedRow[6], 6, ' ', normalFG, ratedSelected)
	requireCell("rated row separator bar", ratedRow[7], 7, '|', normalFG, ratedSelected)
	requireCell("rated row separator right", ratedRow[8], 8, ' ', normalFG, ratedSelected)
	checkLabel("rated row label", ratedRow, 1+scrollTestPrefixWidth, screen.Results.BookLabels[ratedIndex], ratedSelected)
	for column := 1; column <= contentWidth; column++ {
		if got := ratedRow[column].fg&termbox.AttrReverse != 0; got != ratedSelected {
			t.Errorf("rated row column %d reverse = %t, want %t", column, got, ratedSelected)
		}
		if ratedRow[column].bg != background {
			t.Errorf("rated row column %d background = %d, want %d", column, ratedRow[column].bg, background)
		}
	}
	if ratedSelected {
		ratedLabelWidth := len([]rune(LibraryDisplayText(DisplayOpenText(screen.Results.BookLabels[ratedIndex].Text))))
		for column := 1 + scrollTestPrefixWidth + ratedLabelWidth; column <= contentWidth; column++ {
			requireCell("rated row padding", ratedRow[column], column, ' ', normalFG, true)
		}
	}

	// Unrated row: dark gray placeholder with normal separator, matching title accent in the label, no inherited reverse.
	requireCell("unrated row margin", unratedRow[0], 0, ' ', normalFG, false)
	for offset, ch := range []rune("--- -") {
		requireCell("unrated row placeholder", unratedRow[1+offset], 1+offset, ch, noRatingFG, unratedSelected)
	}
	for offset, ch := range []rune(" | ") {
		requireCell("unrated row separator", unratedRow[6+offset], 6+offset, ch, normalFG, unratedSelected)
	}
	checkLabel("unrated row label", unratedRow, 1+scrollTestPrefixWidth, screen.Results.BookLabels[unratedIndex], unratedSelected)
	for column := 0; column <= contentWidth; column++ {
		cell := unratedRow[column]
		if libraryMatchPaneBaseFG(cell.fg) == ratingFG {
			t.Errorf("unrated row column %d used rating color: %+v", column, cell)
		}
		if column == 0 || column >= 1+scrollTestPrefixWidth {
			if libraryMatchPaneBaseFG(cell.fg) == noRatingFG {
				t.Errorf("unrated row column %d used placeholder color outside prefix: %+v", column, cell)
			}
		}
		if got := cell.fg&termbox.AttrReverse != 0; got != unratedSelected {
			t.Errorf("unrated row column %d reverse = %t, want %t", column, got, unratedSelected)
		}
	}
	unratedLabelWidth := len([]rune(LibraryDisplayText(DisplayOpenText(screen.Results.BookLabels[unratedIndex].Text))))
	for column := 1 + scrollTestPrefixWidth + unratedLabelWidth; column <= contentWidth; column++ {
		if libraryMatchPaneBaseFG(unratedRow[column].fg) == accentFG {
			t.Errorf("unrated row padding column %d inherited match accent: %+v", column, unratedRow[column])
		}
	}
}

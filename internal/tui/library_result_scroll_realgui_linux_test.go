//go:build linux

package tui

import (
	"bytes"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"ader/internal/library"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
	"github.com/nsf/termbox-go"
)

const (
	libraryResultScrollRealGUIEnv          = "ADER_TUI_LIBRARY_RESULT_SCROLL_REAL_GUI"
	libraryResultScrollRealGUIAmbiguousEnv = "ADER_TUI_LIBRARY_RESULT_SCROLL_REAL_GUI_AMBIGUOUS"
)

func TestTC03_LibraryResultScrollRealGUICells(t *testing.T) {
	if os.Getenv(libraryResultScrollRealGUIEnv) == "1" {
		testLibraryResultScrollRealGUICells(t)
		return
	}
	if os.Getenv(libraryResultScrollRealGUIAmbiguousEnv) == "1" {
		testLibraryResultScrollRealGUIAmbiguousPTY(t)
		return
	}
	runRealGUITest(t, "TestTC03_LibraryResultScrollRealGUICells", 80, 24,
		[]string{libraryResultScrollRealGUIEnv + "=1"}, false)
	var emitted bytes.Buffer
	runRealGUITest(t, "TestTC03_LibraryResultScrollRealGUICells", 22, 10,
		[]string{libraryResultScrollRealGUIAmbiguousEnv + "=1", "RUNEWIDTH_EASTASIAN=1"}, false, &emitted)
	requireLibraryResultScrollPTYASCIIClip(t, emitted.Bytes())
}

// libraryResultScrollPTYASCIIClipBeforeScrollbar reports whether output contains
// the ASCII clipping marker immediately before a scrollbar glyph with only SGR
// transitions allowed in between.
func libraryResultScrollPTYASCIIClipBeforeScrollbar(output []byte) bool {
	const marker = "..."
	for index := 0; index+len(marker) <= len(output); index++ {
		if string(output[index:index+len(marker)]) != marker {
			continue
		}
		cursor := index + len(marker)
		for cursor+1 < len(output) && output[cursor] == 0x1b {
			if output[cursor+1] == '[' {
				end := cursor + 2
				for end < len(output) && (output[end] < 0x40 || output[end] > 0x7e) {
					end++
				}
				if end < len(output) && output[end] == 'm' {
					cursor = end + 1
					continue
				}
				break
			}
			// Termbox's builtin xterm sgr0 emits an ESC ( B charset reset
			// alongside its SGR reset.
			if output[cursor+1] == '(' && cursor+2 < len(output) &&
				output[cursor+2] >= 0x30 && output[cursor+2] <= 0x7e {
				cursor += 3
				continue
			}
			break
		}
		if cursor >= len(output) {
			continue
		}
		ch, _ := utf8.DecodeRune(output[cursor:])
		if ch == '▓' || ch == '░' {
			return true
		}
	}
	return false
}

func requireLibraryResultScrollPTYASCIIClip(t *testing.T, emitted []byte) {
	t.Helper()
	if libraryResultScrollPTYASCIIClipBeforeScrollbar(emitted) {
		return
	}
	tailStart := max(0, len(emitted)-1024)
	t.Fatalf("ambiguous PTY output did not emit ASCII ... immediately before a scrollbar (only SGR transitions allowed between); tail=%q",
		emitted[tailStart:])
}

func libraryScrollTerminalRowMatches(
	actual []libraryMatchPaneCell,
	expected []libraryCountStyledCell,
) bool {
	if len(actual) < len(expected) {
		return false
	}
	for column, want := range expected {
		cell := actual[column]
		if cell.ch != want.ch {
			return false
		}
		if libraryMatchPaneBaseFG(cell.fg) != termbox.Attribute(want.fg+1) {
			return false
		}
		if (cell.fg&termbox.AttrReverse != 0) != want.reverse {
			return false
		}
		if cell.bg != termbox.Attribute(want.bg+1) {
			return false
		}
	}
	return true
}

func requireLibraryScrollTerminalRow(
	t *testing.T,
	actual []libraryMatchPaneCell,
	expected []libraryCountStyledCell,
	description string,
) {
	t.Helper()
	if len(actual) < len(expected) {
		t.Fatalf("%s row has %d cells, want at least %d", description, len(actual), len(expected))
	}
	for column, want := range expected {
		cell := actual[column]
		if cell.ch != want.ch {
			t.Errorf("%s column %d rune = %q, want %q", description, column, cell.ch, want.ch)
		}
		wantFG := termbox.Attribute(want.fg + 1)
		if got := libraryMatchPaneBaseFG(cell.fg); got != wantFG {
			t.Errorf("%s column %d (%q) foreground = %d, want %d",
				description, column, cell.ch, got, wantFG)
		}
		if got := cell.fg&termbox.AttrReverse != 0; got != want.reverse {
			t.Errorf("%s column %d (%q) reverse = %t, want %t",
				description, column, cell.ch, got, want.reverse)
		}
		if wantBG := termbox.Attribute(want.bg + 1); cell.bg != wantBG {
			t.Errorf("%s column %d (%q) background = %d, want %d",
				description, column, cell.ch, cell.bg, wantBG)
		}
	}
}

// terminalAccentedText extracts visible runes whose terminal foreground is the
// supplied accent attribute, ignoring wide-character filler cells.
func terminalAccentedText(cells []libraryMatchPaneCell, accent termbox.Attribute) string {
	var text strings.Builder
	for _, cell := range cells {
		if libraryMatchPaneBaseFG(cell.fg) != accent {
			continue
		}
		if cell.ch == 0 {
			text.WriteByte(' ')
			continue
		}
		text.WriteRune(cell.ch)
	}
	return text.String()
}

func scrollTerminalBodyText(cells []libraryMatchPaneCell, start, width int) string {
	var text strings.Builder
	end := min(start+width, len(cells))
	for column := start; column < end; column++ {
		ch := cells[column].ch
		if ch == 0 {
			ch = ' '
		}
		text.WriteRune(ch)
	}
	return text.String()
}

func libraryScrollRowOffset(
	t *testing.T,
	actual []libraryMatchPaneCell,
	label library.BookLabel,
	present bool,
	score uint8,
	contentWidth int,
	selected bool,
	theme Theme,
) int {
	t.Helper()
	last := libraryTestExpectedLast(t, label, contentWidth-scrollTestPrefixWidth)
	for offset := 0; offset <= last; offset++ {
		expected := libraryTestBookRowCells(t, label, present, score, contentWidth, selected, offset, theme)
		if libraryScrollTerminalRowMatches(actual, expected) {
			return offset
		}
	}
	return -1
}

func testLibraryResultScrollRealGUICells(t *testing.T) {
	configDir, stateDir, homeDir := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", configDir)
	t.Setenv("XDG_STATE_HOME", stateDir)
	t.Setenv("HOME", homeDir)
	t.Setenv("LOCALAPPDATA", homeDir)
	t.Setenv("USERPROFILE", homeDir)

	root := t.TempDir()
	writeLibraryRatingCatalog(t, root, scrollTestCatalogSchema,
		tuiINPXRow("Signal Writer With Long Name", "Moving Signal Rated Book With Long Tail", "rated", "fb2", "0", "5"),
		tuiINPXRow("Plain Writer", "Unselected Signal Unrated Book With Long Tail", "unrated", "fb2", "0", ""),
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
	receiveLibraryScreenEvent(t, callbacks)()
	if screen.Pending || screen.Results.Err != nil {
		t.Fatalf("screen search pending=%t err=%v", screen.Pending, screen.Results.Err)
	}
	if len(screen.Results.Books) != 2 || len(screen.Results.BookLabels) != 2 {
		t.Fatalf("screen results = %d books, %d labels; want two fixture entries",
			len(screen.Results.Books), len(screen.Results.BookLabels))
	}
	ratedIndex, unratedIndex := -1, -1
	for index, entry := range screen.Results.Books {
		switch entry.Metadata.Title {
		case "Moving Signal Rated Book With Long Tail":
			ratedIndex = index
		case "Unselected Signal Unrated Book With Long Tail":
			unratedIndex = index
		}
	}
	if ratedIndex < 0 || unratedIndex < 0 {
		t.Fatalf("screen books %+v missing rated or unrated fixture", screen.Results.Books)
	}
	screen.Selection = OpenList{Selected: ratedIndex, Top: 0}

	r := AppPresenter{
		workingDir:    root,
		startDir:      root,
		themeIndex:    ThemeIndexForID(DefaultThemeID),
		libraryScreen: screen,
	}
	theme := r.activeTheme()
	g, err := gocui.NewGui(gocui.Output256)
	if err != nil {
		t.Fatalf("gocui.NewGui: %v", err)
	}
	defer g.Close()
	g.SetManagerFunc(terminalForTest(&r).layout)
	loop := startRealGUILoop(g)
	defer func() {
		stopErr := loop.stop(g)
		if stopErr != nil && !errors.Is(stopErr, gocui.ErrQuit) {
			t.Errorf("stop MainLoop: %v", stopErr)
		}
	}()
	waitRealGUI(t, g, loop, "scroll results painted", func() bool {
		text := libraryRatingPaneText(sampleLibraryMatchPane(g))
		return strings.Contains(text, "Moving") && strings.Contains(text, "Unselected")
	})
	initial := realGUIUpdate(t, g, loop, "initial scroll pane sample", func() libraryMatchPaneSample {
		return sampleLibraryMatchPane(g)
	})
	if !initial.ok {
		t.Fatal("initial real GUI pane sample unavailable")
	}
	contentWidth := libraryMatchPaneContentWidth(t, initial)
	if contentWidth < scrollTestPrefixWidth+scrollTestMinBodyWidth {
		t.Fatalf("pane content width = %d, want room for prefix and body", contentWidth)
	}
	if len(initial.rows) <= ratedIndex || len(initial.rows) <= unratedIndex {
		t.Fatalf("sampled %d pane rows, need rated index %d and unrated index %d",
			len(initial.rows), ratedIndex, unratedIndex)
	}
	ratedLabel := screen.Results.BookLabels[ratedIndex]
	unratedLabel := screen.Results.BookLabels[unratedIndex]
	expectedRatedStart := libraryTestBookRowCells(t, ratedLabel, true, 5, contentWidth, true, 0, theme)
	expectedUnrated := libraryTestBookRowCells(t, unratedLabel, false, 0, contentWidth, false, 0, theme)
	requireLibraryScrollTerminalRow(t, initial.rows[ratedIndex], expectedRatedStart, "initial rated row")
	requireLibraryScrollTerminalRow(t, initial.rows[unratedIndex], expectedUnrated, "initial unrated row")

	normalFG := termbox.Attribute(theme.FooterText)
	accentFG := termbox.Attribute(theme.FocusColor)
	background := termbox.Attribute(theme.FooterBackground)
	ratingFG := termbox.Attribute(libraryRatingColors[5] + 1)
	noRatingFG := termbox.Attribute(scrollTestNoRatingColor + 1)
	checkCell := func(description string, cell libraryMatchPaneCell, column int, wantCh rune,
		wantFG termbox.Attribute, wantReverse bool) {
		t.Helper()
		if cell.ch != wantCh {
			t.Errorf("%s column %d rune = %q, want %q", description, column, cell.ch, wantCh)
		}
		if got := libraryMatchPaneBaseFG(cell.fg); got != wantFG {
			t.Errorf("%s column %d foreground = %d, want %d", description, column, got, wantFG)
		}
		if got := cell.fg&termbox.AttrReverse != 0; got != wantReverse {
			t.Errorf("%s column %d reverse = %t, want %t", description, column, got, wantReverse)
		}
		if cell.bg != background {
			t.Errorf("%s column %d background = %d, want %d", description, column, cell.bg, background)
		}
	}
	checkPrefix := func(description string, cells []libraryMatchPaneCell, present bool, selected bool) {
		t.Helper()
		checkCell(description+" margin", cells[0], 0, ' ', normalFG, false)
		prefixColor, prefixText := noRatingFG, "--- -"
		if present {
			prefixColor = ratingFG
			prefixText = libraryRatingFaces[5] + " 5"
		}
		for offset, ch := range []rune(prefixText) {
			checkCell(description+" rating prefix", cells[1+offset], 1+offset, ch, prefixColor, selected)
		}
		for offset, ch := range []rune(" | ") {
			checkCell(description+" separator", cells[6+offset], 6+offset, ch, normalFG, selected)
		}
	}
	checkPrefix("initial rated", initial.rows[ratedIndex], true, true)
	checkPrefix("initial unrated", initial.rows[unratedIndex], false, false)
	initialAccent := terminalAccentedText(initial.rows[ratedIndex][1+scrollTestPrefixWidth:], accentFG)
	if initialAccent == "" {
		t.Fatalf("initial rated body %q has no match accents",
			scrollTerminalBodyText(initial.rows[ratedIndex], 1+scrollTestPrefixWidth, contentWidth-scrollTestPrefixWidth))
	}
	unselectedBefore := slices.Clone(initial.rows[unratedIndex])
	fallbackBody := scrollTerminalBodyText(initial.rows[ratedIndex], 1+scrollTestPrefixWidth,
		contentWidth-scrollTestPrefixWidth)
	if !strings.Contains(fallbackBody, "…") {
		t.Errorf("initial overflowing rated body = %q, want trailing ellipsis", fallbackBody)
	}

	waitBodyChanged := func(label string, previous []libraryMatchPaneCell) libraryMatchPaneSample {
		t.Helper()
		waitRealGUI(t, g, loop, label, func() bool {
			sample := sampleLibraryMatchPane(g)
			if !sample.ok || len(sample.rows) <= ratedIndex {
				return false
			}
			return scrollTerminalBodyText(sample.rows[ratedIndex], 1+scrollTestPrefixWidth,
				contentWidth-scrollTestPrefixWidth) !=
				scrollTerminalBodyText(previous, 1+scrollTestPrefixWidth,
					contentWidth-scrollTestPrefixWidth)
		})
		sample := realGUIUpdate(t, g, loop, label+" sample", func() libraryMatchPaneSample {
			return sampleLibraryMatchPane(g)
		})
		if !sample.ok {
			t.Fatalf("%s: pane sample unavailable after body moved", label)
		}
		return sample
	}

	firstMoved := waitBodyChanged("first production scroll tick", initial.rows[ratedIndex])
	firstOffset := libraryScrollRowOffset(t, firstMoved.rows[ratedIndex], ratedLabel, true, 5, contentWidth, true, theme)
	if firstOffset <= 0 {
		t.Fatalf("after first timer tick rated row matched offset %d, body=%q; want positive scroll offset",
			firstOffset, scrollTerminalBodyText(firstMoved.rows[ratedIndex], 1+scrollTestPrefixWidth, contentWidth-scrollTestPrefixWidth))
	}
	requireLibraryScrollTerminalRow(t, firstMoved.rows[ratedIndex],
		libraryTestBookRowCells(t, ratedLabel, true, 5, contentWidth, true, firstOffset, theme),
		"first tick rated row")
	checkPrefix("first tick rated", firstMoved.rows[ratedIndex], true, true)
	firstAccent := terminalAccentedText(firstMoved.rows[ratedIndex][1+scrollTestPrefixWidth:], accentFG)
	if firstAccent == "" {
		t.Errorf("first tick rated body has no match accents: %q",
			scrollTerminalBodyText(firstMoved.rows[ratedIndex], 1+scrollTestPrefixWidth, contentWidth-scrollTestPrefixWidth))
	}
	if firstAccent == initialAccent {
		t.Errorf("match accents stayed %q instead of moving with the scrolled label", firstAccent)
	}
	if !slices.Equal(firstMoved.rows[unratedIndex], unselectedBefore) {
		t.Errorf("unselected unrated row changed after first tick: got %q want %q",
			libraryRatingPaneText(libraryMatchPaneSample{ok: true, rows: [][]libraryMatchPaneCell{firstMoved.rows[unratedIndex]}}),
			libraryRatingPaneText(libraryMatchPaneSample{ok: true, rows: [][]libraryMatchPaneCell{unselectedBefore}}))
	}

	secondMoved := waitBodyChanged("second production scroll tick", firstMoved.rows[ratedIndex])
	secondOffset := libraryScrollRowOffset(t, secondMoved.rows[ratedIndex], ratedLabel, true, 5, contentWidth, true, theme)
	if secondOffset <= 0 || secondOffset == firstOffset {
		t.Fatalf("after second timer tick rated row matched offset %d (first %d), body=%q; want a further scroll offset",
			secondOffset, firstOffset,
			scrollTerminalBodyText(secondMoved.rows[ratedIndex], 1+scrollTestPrefixWidth, contentWidth-scrollTestPrefixWidth))
	}
	requireLibraryScrollTerminalRow(t, secondMoved.rows[ratedIndex],
		libraryTestBookRowCells(t, ratedLabel, true, 5, contentWidth, true, secondOffset, theme),
		"second tick rated row")
	checkPrefix("second tick rated", secondMoved.rows[ratedIndex], true, true)
	checkPrefix("second tick unrated", secondMoved.rows[unratedIndex], false, false)
	if !slices.Equal(secondMoved.rows[unratedIndex], unselectedBefore) {
		t.Error("unselected unrated row changed after second tick")
	}
	secondAccent := terminalAccentedText(secondMoved.rows[ratedIndex][1+scrollTestPrefixWidth:], accentFG)
	if secondAccent == "" {
		t.Errorf("second tick rated body has no match accents: %q",
			scrollTerminalBodyText(secondMoved.rows[ratedIndex], 1+scrollTestPrefixWidth, contentWidth-scrollTestPrefixWidth))
	}
}

func testLibraryResultScrollRealGUIAmbiguousPTY(t *testing.T) {
	if got := runewidth.RuneWidth('…'); got != 2 {
		t.Fatalf("ambiguous ellipsis width = %d, want 2 with RUNEWIDTH_EASTASIAN=1", got)
	}
	configDir, stateDir, homeDir := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", configDir)
	t.Setenv("XDG_STATE_HOME", stateDir)
	t.Setenv("HOME", homeDir)
	t.Setenv("LOCALAPPDATA", homeDir)
	t.Setenv("USERPROFILE", homeDir)

	root := t.TempDir()
	writeLibraryRatingCatalog(t, root, scrollTestCatalogSchema,
		tuiINPXRow("S", "Long Selected Overflowing Title", "selected", "fb2", "0", "5"),
		tuiINPXRow("S", "A", "short-a", "fb2", "0", ""),
		tuiINPXRow("S", "B", "short-b", "fb2", "0", ""),
	)
	dir := newLibraryRatingDirectory(t, root)
	screen := &LibrarySearchPresenter{
		Source: dir,
		Mode:   LibrarySearchAll,
		Query:  "S",
		Order:  LibraryDefaultOrder,
	}
	t.Cleanup(screen.CancelSearch)
	callbacks := make(chan func(), 1)
	screen.RequestSearch(0, library.EntryID{}, func(apply func()) { callbacks <- apply })
	receiveLibraryScreenEvent(t, callbacks)()
	if screen.Pending || screen.Results.Err != nil {
		t.Fatalf("ambiguous search pending=%t err=%v", screen.Pending, screen.Results.Err)
	}
	if len(screen.Results.Books) != 3 || len(screen.Results.BookLabels) != 3 {
		t.Fatalf("ambiguous results = %d books, %d labels; want three fixture books",
			len(screen.Results.Books), len(screen.Results.BookLabels))
	}
	selectedIndex := -1
	for index, entry := range screen.Results.Books {
		if entry.Metadata.Title == "Long Selected Overflowing Title" {
			selectedIndex = index
		}
	}
	if selectedIndex < 0 {
		t.Fatalf("ambiguous books %+v missing long selected fixture", screen.Results.Books)
	}
	screen.Selection = OpenList{Selected: selectedIndex, Top: 0}

	r := AppPresenter{
		workingDir:    root,
		startDir:      root,
		themeIndex:    ThemeIndexForID(DefaultThemeID),
		libraryScreen: screen,
	}
	theme := r.activeTheme()
	g, err := gocui.NewGui(gocui.Output256)
	if err != nil {
		t.Fatalf("gocui.NewGui: %v", err)
	}
	defer g.Close()
	g.SetManagerFunc(terminalForTest(&r).layout)
	loop := startRealGUILoop(g)
	defer func() {
		stopErr := loop.stop(g)
		if stopErr != nil && !errors.Is(stopErr, gocui.ErrQuit) {
			t.Errorf("stop MainLoop: %v", stopErr)
		}
	}()

	type ambiguousSnapshot struct {
		pane          libraryMatchPaneSample
		top, selected int
	}
	sample := func() ambiguousSnapshot {
		return realGUIUpdate(t, g, loop, "ambiguous scroll sample", func() ambiguousSnapshot {
			return ambiguousSnapshot{
				pane:     sampleLibraryMatchPane(g),
				top:      screen.Selection.Top,
				selected: screen.Selection.Selected,
			}
		})
	}
	var snap ambiguousSnapshot
	deadline := time.Now().Add(5 * time.Second)
	for {
		snap = sample()
		if snap.pane.ok && len(snap.pane.rows) > 0 {
			contentWidth := len(snap.pane.rows[0]) - 2
			bodyWidth := contentWidth - scrollTestPrefixWidth
			selectedRow := snap.selected - snap.top
			if bodyWidth > 0 && selectedRow >= 0 && selectedRow < len(snap.pane.rows) &&
				scrollTerminalBodyText(snap.pane.rows[selectedRow], 1+scrollTestPrefixWidth, bodyWidth) == "S..." {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for ambiguous selected body S...; pane=%q", libraryRatingPaneText(snap.pane))
		}
		time.Sleep(2 * time.Millisecond)
	}
	contentWidth := libraryMatchPaneContentWidth(t, snap.pane)
	if contentWidth != 12 {
		t.Fatalf("ambiguous pane content width = %d, want 12 (body width 4)", contentWidth)
	}
	bodyWidth := contentWidth - scrollTestPrefixWidth
	if bodyWidth != 4 {
		t.Fatalf("ambiguous body width = %d, want 4", bodyWidth)
	}
	visibleRows := len(snap.pane.rows)
	if visibleRows != 2 {
		t.Fatalf("ambiguous PTY sampled %d rows, want 2", visibleRows)
	}
	selectedRow := snap.selected - snap.top
	if selectedRow < 0 || selectedRow >= visibleRows {
		t.Fatalf("ambiguous selected index %d top %d maps to row %d outside %d visible rows",
			snap.selected, snap.top, selectedRow, visibleRows)
	}
	bar := libraryCountExpectedScrollbar(visibleRows, snap.top, len(screen.Results.Books))
	if len(bar) != visibleRows {
		t.Fatalf("ambiguous fixture count=%d rows=%d produced no vertical scrollbar", len(screen.Results.Books), visibleRows)
	}
	normalFG := termbox.Attribute(theme.FooterText)
	background := termbox.Attribute(theme.FooterBackground)
	for rowIndex, row := range snap.pane.rows {
		if len(row) != contentWidth+2 {
			t.Fatalf("ambiguous row %d has %d cells, want %d", rowIndex, len(row), contentWidth+2)
		}
		wantBar, _ := utf8.DecodeRuneInString(bar[rowIndex])
		scrollCell := row[len(row)-1]
		if scrollCell.ch != wantBar {
			t.Errorf("ambiguous row %d last column rune = %q, want scrollbar %q", rowIndex, scrollCell.ch, wantBar)
		}
		if libraryMatchPaneBaseFG(scrollCell.fg) != normalFG || scrollCell.bg != background ||
			scrollCell.fg&termbox.AttrReverse != 0 {
			t.Errorf("ambiguous row %d scrollbar style = %+v, want normal fg=%d bg=%d without reverse",
				rowIndex, scrollCell, normalFG, background)
		}
		if body := scrollTerminalBodyText(row, 1+scrollTestPrefixWidth, bodyWidth); strings.ContainsRune(body, '…') {
			t.Errorf("ambiguous row %d body %q emitted single-glyph ellipsis", rowIndex, body)
		}
	}

	selectedCells := snap.pane.rows[selectedRow]
	selectedEntry := screen.Results.Books[snap.selected]
	selectedLabel := screen.Results.BookLabels[snap.selected]
	score, present := selectedEntry.LibraryRating()
	if !present || score != 5 {
		t.Fatalf("ambiguous selected entry rating = (%d, %t), want (5, true)", score, present)
	}
	expected := libraryTestBookRowCells(t, selectedLabel, present, score, contentWidth, true, 0, theme)
	requireLibraryScrollTerminalRow(t, selectedCells, expected, "ambiguous selected row")
	body := scrollTerminalBodyText(selectedCells, 1+scrollTestPrefixWidth, bodyWidth)
	if body != "S..." {
		t.Errorf("ambiguous selected body = %q, want %q", body, "S...")
	}
	if selectedCells[len(selectedCells)-2].ch != '.' ||
		selectedCells[len(selectedCells)-3].ch != '.' ||
		selectedCells[len(selectedCells)-4].ch != '.' {
		t.Errorf("ambiguous selected row does not place ASCII ... immediately before last-column scrollbar: body=%q", body)
	}
}

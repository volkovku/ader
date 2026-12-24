//go:build linux

package tui

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"ader/internal/book"
	"ader/internal/history"
	"ader/internal/piper"
	"ader/internal/tts"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
	"github.com/nsf/termbox-go"
	"golang.org/x/sys/unix"
)

const textSelectionRealGUIEnv = "ADER_TUI_TEXT_SELECTION_REAL_GUI"

func textSelectionGUI(t *testing.T, loaded bool) (*chapterModalGUI, *AppPresenter, *chapterModalSaves) {
	t.Helper()
	rows := make([]SourceLine, 100)
	for i := range rows {
		rows[i].Text = "abcd"
	}
	r, saves := chapterModalReaderFromRows(t, rows, 0)
	r.Loaded = loaded
	return startChapterModalGUI(t, r), r, saves
}

func waitTextSelectionGUI(t *testing.T, gui *chapterModalGUI, label string, ready func() bool) {
	t.Helper()
	waitRealGUI(t, gui.g, gui.loop, label, ready)
}

func textSelectionCaretAt(g *gocui.Gui, name string, x, y int) bool {
	v := g.CurrentView()
	if !g.Cursor || v == nil || v.Name() != name {
		return false
	}
	cx, cy := v.Cursor()
	return cx == x && cy == y
}

func textSelectionReverseCells(g *gocui.Gui, name string, x, y int) string {
	left, top, _, _, err := g.ViewPosition(name)
	if err != nil {
		return ""
	}
	width, _ := termbox.Size()
	cells := termbox.CellBuffer()
	start := (top+1+y)*width + left + 1 + x
	var highlights strings.Builder
	for _, cell := range cells[start : start+4] {
		if cell.Fg&termbox.AttrReverse != 0 {
			highlights.WriteRune(cell.Ch)
		}
	}
	return highlights.String()
}

func TestTC03_TextSelectionRealTerminal(t *testing.T) {
	if os.Getenv(textSelectionRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 80, 24, []string{textSelectionRealGUIEnv + "=1"}, true)
		return
	}
	gui, r, saves := textSelectionGUI(t, false)
	wait := func(label string, ready func() bool) { waitTextSelectionGUI(t, gui, label, ready) }
	wait("reader frame", func() bool { return realGUIFrameText(gui.g, "left") == "No book open" })
	gui.send(t, "v", "v without a book")
	wait("no caret without book", func() bool { return !gui.g.Cursor })
	realGUIUpdate(t, gui.g, gui.loop, "open fixture", func() bool { r.Loaded = true; return true })
	wait("spread", func() bool { return r.CurrentPage == 1 && r.TotalPages >= 3 })

	gui.send(t, "t", "open theme picker")
	wait("theme picker focus", func() bool { return chapterCurrentViewName(gui.g) == ThemePickerPane })
	gui.send(t, "v", "v in theme picker")
	wait("theme picker keeps focus", func() bool { return chapterCurrentViewName(gui.g) == ThemePickerPane })
	gui.send(t, chapterModalEsc, "close theme picker")
	wait("plain reading focus", func() bool { return chapterCurrentViewName(gui.g) == "status" })

	originalSourceLines := r.SourceLines
	realGUIUpdate(t, gui.g, gui.loop, "load empty book", func() bool {
		r.SourceLines = nil
		r.Loaded = true
		r.PageWidth = 0
		return true
	})
	wait("empty loaded book rendered", func() bool {
		return r.TotalPages == 1 && strings.TrimSpace(realGUIFrameText(gui.g, "left")) == "" &&
			!r.Selecting() && !gui.g.Cursor && chapterCurrentViewName(gui.g) == "status"
	})
	gui.send(t, "v", "v with no selectable text")
	wait("empty viewport leaves focus and caret unchanged", func() bool {
		return !r.Selecting() && !gui.g.Cursor && chapterCurrentViewName(gui.g) == "status"
	})
	realGUIUpdate(t, gui.g, gui.loop, "load preformatted whitespace", func() bool {
		r.SourceLines = []SourceLine{{Text: " \u00a0\u3000 ", Preformatted: true}}
		r.PageWidth = 0
		return true
	})
	wait("preformatted whitespace rendered", func() bool {
		return strings.Contains(realGUIFrameText(gui.g, "left"), "\u00a0\u3000")
	})
	gui.send(t, "v", "v with only Unicode whitespace")
	wait("whitespace viewport leaves focus and caret unchanged", func() bool {
		return !r.Selecting() && !gui.g.Cursor && chapterCurrentViewName(gui.g) == "status"
	})
	realGUIUpdate(t, gui.g, gui.loop, "restore selectable lines", func() bool {
		r.SourceLines = originalSourceLines
		r.PageWidth = 0
		return true
	})
	wait("restored book reflowed", func() bool { return len(r.Lines) > 0 && r.TotalPages >= 3 })
	gui.send(t, "v", "enter selection")
	wait("caret on first text", func() bool { return textSelectionCaretAt(gui.g, "left", 0, 0) })
	// A split CSI sequence must still be parsed as one Shift-arrow event.
	writeRealGUIInput(t, gui.master, "\x1b[1;2", "partial shift-arrow")
	time.Sleep(10 * time.Millisecond)
	gui.send(t, "C", "complete split shift-arrow")
	wait("split shift-arrow selection", func() bool {
		return textSelectionCaretAt(gui.g, "left", 1, 0) &&
			textSelectionReverseCells(gui.g, "left", 0, 0) == "a"
	})
	for _, step := range []struct {
		input, first, second string
		x, y                 int
	}{
		{"\x1b[1;2B", "abcd", "a", 1, 1},
		{"\x1b[1;2D", "abcd", "", 0, 1},
		{"\x1b[1;2A", "", "", 0, 0},
	} {
		gui.send(t, step.input, "shift arrow")
		wait("shift-arrow caret and rendered cells", func() bool {
			return textSelectionCaretAt(gui.g, "left", step.x, step.y) &&
				textSelectionReverseCells(gui.g, "left", 0, 0) == step.first &&
				textSelectionReverseCells(gui.g, "left", 0, 1) == step.second
		})
	}
	leftRows := realGUIUpdate(t, gui.g, gui.loop, "measure left page", func() int { return r.PageStarts[1] })
	gui.send(t, strings.Repeat(chapterModalDown, leftRows), "move to right page")
	wait("caret on right page", func() bool { return textSelectionCaretAt(gui.g, "right", 0, 0) })
	gui.send(t, chapterModalRight+chapterModalPgDn+"j??ctol", "toggle help and try ordinary shortcuts in selection")
	wait("right-page caret without turning or opening dialogs", func() bool {
		return textSelectionCaretAt(gui.g, "right", 1, 0) && r.CurrentPage == 1 && len(saves.snapshot()) == 0
	})
	gui.send(t, "\x1b[1;2C", "select on right page")
	wait("right-page highlight", func() bool { return textSelectionReverseCells(gui.g, "right", 0, 0) == "b" })
	gui.send(t, chapterModalEsc, "leave selection")
	wait("caret and selection cleared", func() bool {
		return !gui.g.Cursor && chapterCurrentViewName(gui.g) == "status" &&
			textSelectionReverseCells(gui.g, "right", 0, 0) == "" && r.CurrentPage == 1
	})
	gui.send(t, chapterModalRight, "right arrow pages again")
	wait("saved page turn", func() bool { return r.CurrentPage == 3 && len(saves.snapshot()) == 1 })

	gui.send(t, "vv", "restart selection with Shift toggled on before resize")
	wait("caret before resize", func() bool { return textSelectionCaretAt(gui.g, "left", 0, 0) })
	if err := unix.IoctlSetWinsize(int(os.Stdin.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Col: 82, Row: 25}); err != nil {
		t.Fatalf("resize terminal: %v", err)
	}
	wait("resize exits without saving progress", func() bool {
		width, _ := gui.g.Size()
		return width == 82 && !gui.g.Cursor && chapterCurrentViewName(gui.g) == "status" && len(saves.snapshot()) == 1
	})
	gui.send(t, "lv"+strings.Repeat(chapterModalDown, 2), "open selection and move in one batch")
	wait("same-batch movement stays on the newly single page", func() bool {
		return r.Visible == 1 && textSelectionCaretAt(gui.g, "left", 0, 2) &&
			!chapterViewPresent(gui.g, "right") && r.Selection().Text == "" && len(saves.snapshot()) == 1
	})
	gui.send(t, chapterModalEsc, "leave single-page selection")
	realGUIUpdate(t, gui.g, gui.loop, "load narrow grapheme fixture", func() bool {
		r.SourceLines = []SourceLine{{Text: "e\u0301z"}}
		r.Position.Offset, r.Position.Row = 0, 0
		r.PageWidth = 0
		return true
	})
	if err := unix.IoctlSetWinsize(int(os.Stdin.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Col: 5, Row: 25}); err != nil {
		t.Fatalf("resize to one text cell: %v", err)
	}
	wait("overwide grapheme is not partially painted", func() bool {
		width, _ := gui.g.Size()
		x, y, _, _, err := gui.g.ViewPosition("left")
		if width != 5 || err != nil {
			return false
		}
		cells := termbox.CellBuffer()
		first := (y+1)*width + x + 1
		return (cells[first].Ch == ' ' || cells[first].Ch == 0) && cells[first+width].Ch == 'z'
	})
	gui.send(t, "v", "skip clipped grapheme and select visible text")
	wait("caret on the first fully visible grapheme", func() bool {
		return textSelectionCaretAt(gui.g, "left", 0, 1)
	})
}

func TestTC04_TextSelectionNarration(t *testing.T) {
	if os.Getenv(textSelectionRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 80, 24, []string{textSelectionRealGUIEnv + "=1"}, true)
		return
	}
	gui, r, saves := textSelectionGUI(t, true)
	wait := func(label string, ready func() bool) { waitTextSelectionGUI(t, gui, label, ready) }
	wait("spread", func() bool { return r.CurrentPage == 1 && r.TotalPages >= 3 })
	job := &narrationJob{Playing: true, Playback: piper.NewPlayback()}
	realGUIUpdate(t, gui.g, gui.loop, "start narration fixture", func() bool { r.narration.Job = job; return true })
	gui.send(t, "v\x1b[1;2C", "select while narration plays")
	wait("selection during narration", func() bool { return textSelectionCaretAt(gui.g, "left", 1, 0) })
	realGUIUpdate(t, gui.g, gui.loop, "narrate text on same viewport", func() bool {
		r.updateNarrationHighlight(tts.Span{Start: 2, End: 3})
		return true
	})
	wait("selection stays when narration remains on viewport", func() bool {
		return r.narration.Job == job && len(saves.snapshot()) == 0 && textSelectionCaretAt(gui.g, "left", 1, 0) &&
			textSelectionReverseCells(gui.g, "left", 0, 0) == "ac"
	})
	realGUIUpdate(t, gui.g, gui.loop, "narrate off-screen text", func() bool {
		start := r.PagePosition(3).Offset
		r.updateNarrationHighlight(tts.Span{Start: start, End: start + 1})
		return true
	})
	wait("narration turns page and clears selection", func() bool {
		return r.narration.Job == job && r.CurrentPage == 3 && !gui.g.Cursor && len(saves.snapshot()) == 1
	})
}

func TestTextSelectionLayoutToggleInSameEventBatch(t *testing.T) {
	if os.Getenv(textSelectionRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 62, 24, []string{textSelectionRealGUIEnv + "=1"}, true)
		return
	}
	r, _ := chapterModalReaderFromRows(t, []SourceLine{{Text: "AB", TitleRole: BookTitleText}}, 0)
	gui := startChapterModalGUI(t, r)
	wait := func(label string, ready func() bool) { waitTextSelectionGUI(t, gui, label, ready) }
	wait("initial spread uses 27 text columns", func() bool {
		left, err := gui.g.View("left")
		if err != nil {
			return false
		}
		width, _ := left.Size()
		return width == 27 && r.Visible == 2
	})
	gui.send(t, "lv", "switch to a single page and start selection")
	wait("centered title selection uses the full single-page width", func() bool {
		left, err := gui.g.View("left")
		if err != nil {
			return false
		}
		width, _ := left.Size()
		return width == 56 && textSelectionCaretAt(gui.g, "left", 27, 0)
	})
	gui.send(t, chapterModalEsc, "leave selection")
	wait("selection closed", func() bool { return !r.Selecting() })

	realGUIUpdate(t, gui.g, gui.loop, "load first page with no selectable text", func() bool {
		r.SourceLines = make([]SourceLine, r.PageRows+1)
		for index := 0; index < r.PageRows; index++ {
			r.SourceLines[index] = SourceLine{Text: " ", Preformatted: true}
		}
		r.SourceLines[r.PageRows] = SourceLine{Text: "Visible text"}
		r.PageWidth = 0
		return true
	})
	wait("single page is blank and the next page has text", func() bool {
		return r.TotalPages == 2 && strings.TrimSpace(realGUIFrameText(gui.g, "left")) == ""
	})
	gui.send(t, "lv", "switch to a spread and start selection")
	wait("selection focuses the newly created right page", func() bool {
		return textSelectionCaretAt(gui.g, "right", 0, 0)
	})
}

func TestTextSelectionShieldsReaderShortcutsInSameEventBatch(t *testing.T) {
	if os.Getenv(textSelectionRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 80, 24, []string{textSelectionRealGUIEnv + "=1"}, true)
		return
	}
	dir := clipboardHelper(t, "xclip")
	clipboardFixtureFlag(t, dir, "fail", true)
	rows := make([]SourceLine, 100)
	for i := range rows {
		rows[i].Text = "abcd"
	}
	r, saves := chapterModalReaderFromRows(t, rows, 0)
	r.narration.Engine = piper.Engine{Model: "test"}
	playback := piper.NewPlayback()
	job := &narrationJob{Playing: true, Playback: playback, Cancel: func() {}}
	r.narration.Job = job
	gui := startChapterModalGUI(t, r)
	wait := func(label string, ready func() bool) { waitTextSelectionGUI(t, gui, label, ready) }
	wait("initial reader focus", func() bool { return chapterCurrentViewName(gui.g) == "status" })

	gui.send(t, "v\x1b[1;2C\x03 s\t"+chapterModalPgDn+"jcol", "reader shortcuts during selection")
	wait("selection owns reader input", func() bool {
		state := r.Selection()
		return textSelectionCaretAt(gui.g, "left", 1, 0) && state.Text == "a" &&
			r.CurrentPage == 1 && len(saves.snapshot()) == 0 &&
			r.narration.Job == job && !playback.Paused()
	})
	if got := strings.Count(clipboardFixtureFile(t, dir, "calls"), "\n"); got != 1 {
		t.Fatalf("plain c should attempt one clipboard write while Ctrl+C does not: got %d attempts", got)
	}

	gui.send(t, "?", "open selection help")
	wait("selection shortcuts take focus", func() bool {
		keys := realGUIFrameText(gui.g, HelpPane)
		return chapterCurrentViewName(gui.g) == HelpPane && !gui.g.Cursor && r.Selection().Text == "a" &&
			strings.Contains(keys, "Extend selection") && strings.Contains(keys, "Copy selected text") &&
			!strings.Contains(keys, "Next page")
	})
	gui.send(t, "?\x1b[1;2C", "close help and extend selection in one batch")
	wait("selection resumes at the same caret", func() bool {
		return textSelectionCaretAt(gui.g, "left", 2, 0) && r.Selection().Text == "ab" &&
			textSelectionReverseCells(gui.g, "left", 0, 0) == "ab"
	})
	gui.send(t, "?", "reopen selection help")
	wait("selection help reopens", func() bool { return chapterCurrentViewName(gui.g) == HelpPane })
	gui.send(t, chapterModalEsc, "dismiss selection help")
	wait("Esc restores the selection", func() bool {
		return textSelectionCaretAt(gui.g, "left", 2, 0) && r.Selection().Text == "ab"
	})

	gui.send(t, "q?", "quit selection and open Help in one batch")
	wait("help takes focus after selection exits", func() bool {
		return chapterCurrentViewName(gui.g) == HelpPane && !r.Selecting() && !gui.g.Cursor
	})
	help := realGUIUpdate(t, gui.g, gui.loop, "read the Reader shortcuts", func() string {
		return realGUIFrameText(gui.g, HelpPane)
	})
	if !strings.Contains(help, "q / Esc         Leave selection") || !strings.Contains(help, "q / Ctrl+C      Quit") {
		t.Fatalf("Reader help should show selection exit and ordinary quit: %q", help)
	}
	gui.send(t, chapterModalEsc+chapterModalRight, "close Help and turn the page in one batch")
	wait("reader restores ordinary page turns", func() bool {
		return chapterCurrentViewName(gui.g) == "status" && r.CurrentPage == 3 && len(saves.snapshot()) == 1
	})

	writeRealGUIInput(t, gui.master, "vqq", "leave empty selection and quit in one event batch")
	select {
	case <-gui.loop.done:
		if !errors.Is(gui.loop.err, gocui.ErrQuit) {
			t.Fatalf("quit returned %v", gui.loop.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the second q did not quit after leaving selection")
	}
}

func TestTextSelectionClipboardRealTerminal(t *testing.T) {
	if os.Getenv(textSelectionRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 80, 24, []string{textSelectionRealGUIEnv + "=1"}, true)
		return
	}
	dir := clipboardHelper(t, "xclip")
	const grapheme, extend = "e\u0301", "\x1b[1;2C"
	r, saves := chapterModalReaderFromRows(t, []SourceLine{{Text: grapheme + "lan"}, {Text: "Chapter", Chapter: true}}, 0)
	gui := startChapterModalGUI(t, r)
	wait := func(label string, ready func() bool) { waitTextSelectionGUI(t, gui, label, ready) }
	focus := func(name string) bool { return chapterCurrentViewName(gui.g) == name }
	reading := func() bool { return focus("status") && !r.Selecting() && !gui.g.Cursor }
	wait("normal reading", reading)
	original := realGUIUpdate(t, gui.g, gui.loop, "capture reading position", func() history.Position { return r.Position })
	assertPosition := func() {
		t.Helper()
		wait("same page, position and journal", func() bool {
			return r.CurrentPage == 1 && r.Position == original && len(saves.snapshot()) == 0
		})
	}
	assertClipboard := func(attempts int, payload string) {
		t.Helper()
		if got := strings.Count(clipboardFixtureFile(t, dir, "calls"), "\n"); got != attempts {
			t.Fatalf("clipboard attempts = %d, want %d", got, attempts)
		}
		if got := clipboardFixtureFile(t, dir, "payload"); got != payload {
			t.Fatalf("clipboard = %q, want %q", got, payload)
		}
	}
	diagnostic := func() bool {
		return strings.Contains(realGUIFrameText(gui.g, "book-status"), "Clipboard")
	}

	gui.send(t, "c", "open Chapters outside selection")
	wait("plain c opens Chapters without copying", func() bool { return focus(ChapterPane) && !copyNoticeTextVisible() })
	gui.send(t, chapterModalEsc, "close Chapters")
	wait("back to reading", reading)
	assertClipboard(0, "")
	gui.send(t, "vc", "start and try an empty selection")
	wait("empty copy leaves the caret focused", func() bool {
		return textSelectionCaretAt(gui.g, "left", 0, 0) && r.Selection().Text == "" && !diagnostic() && !copyNoticeTextVisible()
	})
	assertClipboard(0, "")

	gui.send(t, extend+"C\x03", "select one grapheme, then send uppercase C and Ctrl+C")
	selected := func() bool { return focus("left") && gui.g.Cursor && r.Selection().Text == grapheme }
	wait("modified keys leave the exact range selected", selected)
	assertClipboard(0, "")
	clipboardFixtureFlag(t, dir, "fail", true)
	gui.send(t, "c", "copy with unavailable clipboard")
	wait("failure keeps selection and exposes a diagnostic", func() bool {
		return selected() && diagnostic() && !copyNoticeTextVisible()
	})
	assertClipboard(1, "")
	assertPosition()

	clipboardFixtureFlag(t, dir, "fail", false)
	clipboardFixtureFlag(t, dir, "persist", true)
	gui.send(t, "c", "retry with persistent clipboard owner")
	wait("successful retry shows a centered Gruvbox notice without changing focus", func() bool {
		return reading() && r.Selection().Text == "" && !diagnostic() && copyNoticeCellsMatch(223, 237)
	})
	assertClipboard(2, grapheme)
	if clipboardFixtureFile(t, dir, "pid") == "" {
		t.Fatal("clipboard helper did not leave its background owner")
	}
	clipboardFixtureFlag(t, dir, "persist", false)
	assertPosition()

	gui.send(t, "vc", "start a new selection and try copying it empty")
	wait("new empty selection dismisses the notice", func() bool {
		return textSelectionCaretAt(gui.g, "left", 0, 0) && !copyNoticeTextVisible()
	})
	gui.send(t, chapterModalEsc+"v"+chapterModalRight+extend+"c"+openChaptersKeys, "select a different grapheme, copy, then open Chapters in the same event batch")
	wait("Chapters is focused after copying", func() bool {
		return focus(ChapterPane) && !r.Selecting() && !gui.g.Cursor && !copyNoticeTextVisible()
	})
	assertClipboard(3, "l")
	assertPosition()

	gui.send(t, chapterModalEsc, "return to reader from same-batch Chapters")
	wait("closing Chapters does not resurrect the notice", func() bool { return reading() && !copyNoticeTextVisible() })
	gui.send(t, "vv"+chapterModalRight+"vc", "toggle Shift on, select a grapheme, toggle off and copy")
	wait("confirmation before Help", func() bool { return reading() && copyNoticeCellsMatch(223, 237) })
	assertClipboard(4, grapheme)
	gui.send(t, "?", "open Help")
	wait("Help takes focus and dismisses confirmation", func() bool { return focus(HelpPane) && !copyNoticeTextVisible() })
	gui.send(t, chapterModalEsc, "return to reader from Help")
	wait("closing Help does not resurrect the notice", func() bool { return reading() && !copyNoticeTextVisible() })

	clipboardFixtureFlag(t, dir, "fail", true)
	gui.send(t, "vv"+chapterModalRight+"c", "copy failure with Shift toggled on")
	wait("second failure remains retryable", func() bool { return selected() && diagnostic() && !copyNoticeTextVisible() })
	gui.send(t, chapterModalRight, "extend the range after failed copy")
	wait("failed copy preserves the toggle", func() bool { return r.Selection().Text == grapheme+"l" })
	edge := realGUIUpdate(t, gui.g, gui.loop, "capture caret before toggle", func() int { return r.Selection().Column })
	gui.send(t, "v", "toggle off after a failed copy")
	wait("toggle preserves the range and diagnostic", func() bool {
		return r.Selection().Text == grapheme+"l" && diagnostic() && textSelectionCaretAt(gui.g, "left", edge, 0)
	})
	gui.send(t, chapterModalRight, "collapse to the right edge")
	wait("plain movement collapses the range", func() bool {
		return r.Selection().Text == "" && textSelectionCaretAt(gui.g, "left", edge, 0)
	})
	gui.send(t, "q", "cancel after write failure")
	wait("cancelling clears selection and the clipboard diagnostic", func() bool { return reading() && !diagnostic() })
	gui.send(t, "vv"+chapterModalRight, "extend a new range with Shift toggled on")
	wait("the grapheme is highlighted", func() bool {
		return selected() && textSelectionReverseCells(gui.g, "left", 0, 0) != ""
	})
	gui.send(t, "q", "leave the extended range")
	wait("q clears the highlight and restores reading focus", func() bool {
		return reading() && r.Selection().Text == "" && textSelectionReverseCells(gui.g, "left", 0, 0) == ""
	})
	gui.send(t, "v"+chapterModalRight, "move after restarting selection")
	wait("Shift is off in the new selection", func() bool {
		return textSelectionCaretAt(gui.g, "left", 2, 0) && r.Selection().Text == ""
	})
	gui.send(t, "q", "leave empty selection")
	wait("reading focus restored", reading)
	assertClipboard(5, grapheme)
	assertPosition()
	writeRealGUIInput(t, gui.master, "\x03", "ordinary Ctrl+C quits")
	select {
	case <-gui.loop.done:
		if !errors.Is(gui.loop.err, gocui.ErrQuit) {
			t.Fatalf("Ctrl+C returned %v", gui.loop.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Ctrl+C did not quit after selection ended")
	}
}

func TestTextSelectionClipboardCenteredLeadingCombiningMark(t *testing.T) {
	if os.Getenv(textSelectionRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 80, 24, []string{textSelectionRealGUIEnv + "=1"}, true)
		return
	}
	dir := clipboardHelper(t, "xclip")
	r, saves := chapterModalReaderFromRows(t, []SourceLine{{Text: "\u0301z", TitleRole: BookTitleText}}, 0)
	Themes[r.themeIndex] = Theme{BookTitle: ui.TitleStyle{Alignment: ui.AlignCenter}}
	gui := startChapterModalGUI(t, r)
	wait := func(label string, ready func() bool) { waitTextSelectionGUI(t, gui, label, ready) }
	wait("normal reading", func() bool { return chapterCurrentViewName(gui.g) == "status" })
	gui.send(t, "v\x1b[1;2C", "select first grapheme of centered title")
	wait("selection includes the last alignment space in its rendered grapheme", func() bool {
		state := r.Selection()
		return state.Text == " \u0301" && textSelectionCaretAt(gui.g, "left", state.Column, 0)
	})
	gui.send(t, "c", "copy leading standalone mark without alignment padding")
	wait("reading focus restored without saving", func() bool {
		return !r.Selecting() && !gui.g.Cursor && chapterCurrentViewName(gui.g) == "status" &&
			r.CurrentPage == 1 && len(saves.snapshot()) == 0
	})
	if got, want := clipboardFixtureFile(t, dir, "payload"), "\u0301"; got != want {
		t.Fatalf("clipboard = %q, want %q", got, want)
	}
}

func TestTextSelectionClipboardReverseAcrossOddSpread(t *testing.T) {
	if os.Getenv(textSelectionRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 13, 5, []string{textSelectionRealGUIEnv + "=1"}, true)
		return
	}
	dir := clipboardHelper(t, "xclip")
	r, saves := chapterModalReaderFromRows(t, []SourceLine{{Text: "a"}, {Text: "b"}, {Text: "界"}}, 2)
	Themes[r.themeIndex] = Theme{PagePadding: ui.Padding{Left: 2, Right: 1}}
	gui := startChapterModalGUI(t, r)
	wait := func(label string, ready func() bool) { waitTextSelectionGUI(t, gui, label, ready) }
	wait("spread starts on page two", func() bool { return r.CurrentPage == 2 && r.Visible == 2 })

	gui.send(t, "v"+chapterModalDown+chapterModalRight, "anchor after a grapheme that only fits on the right")
	wait("anchor after wide grapheme", func() bool {
		state := r.Selection()
		return chapterCurrentViewName(gui.g) == "right" && gui.g.Cursor && state.Column == 2 && state.Text == ""
	})
	gui.send(t, "\x1b[1;2A\x1b[1;2A", "extend backward so the anchor no longer fits its pane")
	wait("reverse selection across spreads", func() bool {
		state := r.Selection()
		return r.CurrentPage == 1 && chapterCurrentViewName(gui.g) == "left" && gui.g.Cursor &&
			state.Column == 1 && state.Text == "b\n界" && len(saves.snapshot()) == 1
	})
	original := realGUIUpdate(t, gui.g, gui.loop, "capture reading position", func() history.Position { return r.Position })
	gui.send(t, "c", "copy from logical endpoints while the wide grapheme is off-screen")
	wait("copy returns focus without saving again", func() bool {
		return !r.Selecting() && !gui.g.Cursor && chapterCurrentViewName(gui.g) == "status" &&
			r.CurrentPage == 1 && r.Position == original && len(saves.snapshot()) == 1
	})
	if got, want := clipboardFixtureFile(t, dir, "payload"), "\nb\n界"; got != want {
		t.Fatalf("clipboard = %q, want %q", got, want)
	}
}

func TestTextSelectionCrossesSpreadsInSameEventBatch(t *testing.T) {
	if os.Getenv(textSelectionRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 80, 24, []string{textSelectionRealGUIEnv + "=1"}, true)
		return
	}
	gui, r, saves := textSelectionGUI(t, true)
	wait := func(label string, ready func() bool) { waitTextSelectionGUI(t, gui, label, ready) }
	wait("first full spread", func() bool { return r.CurrentPage == 1 && r.TotalPages >= 5 })
	rows := realGUIUpdate(t, gui.g, gui.loop, "measure first spread", func() int { return r.PageStarts[2] })
	narrationStopped := make(chan struct{})
	realGUIUpdate(t, gui.g, gui.loop, "start playback", func() bool {
		r.narration.Job = &narrationJob{Playing: true, Playback: piper.NewPlayback(), Cancel: func() { close(narrationStopped) }}
		return true
	})
	gui.send(t, "v"+strings.Repeat("\x1b[1;2B", rows)+"\x1b[1;2C", "extend from page 1 across the spread boundary")
	wait("new page caret and visible highlight", func() bool {
		return r.CurrentPage == 3 && textSelectionCaretAt(gui.g, "left", 1, 0) &&
			textSelectionReverseCells(gui.g, "left", 0, 0) == "a" &&
			r.Selection().Text == strings.Repeat("abcd\n", rows)+"a" &&
			len(saves.snapshot()) == 1
	})
	select {
	case <-narrationStopped:
	default:
		t.Fatal("caret turn did not stop narration")
	}
	gui.send(t, "\x1b[1;2A", "shrink back to the first spread")
	wait("caret and range return to the right of the first spread", func() bool {
		v, err := gui.g.View("right")
		if err != nil {
			return false
		}
		_, height := v.Size()
		return r.CurrentPage == 1 && textSelectionCaretAt(gui.g, "right", 1, height-1) &&
			textSelectionReverseCells(gui.g, "right", 0, height-1) == "a" && len(saves.snapshot()) == 2
	})
	gui.send(t, chapterModalRight, "collapse at right edge without advancing")
	wait("ordinary Right collapses selection", func() bool {
		return r.Selection().Text == "" && textSelectionCaretAt(gui.g, "right", 1, r.PageRows-1) &&
			textSelectionReverseCells(gui.g, "right", 0, r.PageRows-1) == "" && len(saves.snapshot()) == 2
	})
}

func TestTextSelectionControlArrowsInRealTerminal(t *testing.T) {
	if os.Getenv(textSelectionRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 80, 24, []string{textSelectionRealGUIEnv + "=1"}, true)
		return
	}
	gui, r, saves := textSelectionGUI(t, true)
	wait := func(label string, ready func() bool) { waitTextSelectionGUI(t, gui, label, ready) }
	wait("first full spread", func() bool { return r.CurrentPage == 1 && r.TotalPages >= 3 })
	rows := realGUIUpdate(t, gui.g, gui.loop, "measure first spread", func() int { return r.PageStarts[2] })

	gui.send(t, "v\x1b[1;5C\x1b[1;3D", "Ctrl+Right jumps and Alt+Left is ignored")
	wait("word start on the second row", func() bool {
		return textSelectionCaretAt(gui.g, "left", 0, 1) && r.Selection().Text == ""
	})
	gui.send(t, "\x1b[1;5A"+strings.Repeat(chapterModalDown, rows-1), "Ctrl+Up moves a row before reaching the spread edge")
	wait("word at the end of the spread", func() bool {
		return textSelectionCaretAt(gui.g, "right", 0, r.PageRows-1)
	})
	writeRealGUIInput(t, gui.master, "\x1b[1;", "first fragment of Ctrl+Shift+Right")
	time.Sleep(10 * time.Millisecond)
	writeRealGUIInput(t, gui.master, "6", "modifier fragment")
	time.Sleep(10 * time.Millisecond)
	gui.send(t, "C\x1b[1;2C", "finish Ctrl+Shift+Right, then extend by one grapheme")
	wait("word selection crosses the spread", func() bool {
		return textSelectionCaretAt(gui.g, "left", 1, 0) && r.CurrentPage == 3 &&
			r.Selection().Text == "abcd\na" && textSelectionReverseCells(gui.g, "left", 0, 0) == "a" &&
			len(saves.snapshot()) == 1
	})
	gui.send(t, "\x1b[1;6B", "extend vertically with Ctrl+Shift+Down")
	wait("vertical move retains the preferred column", func() bool {
		return textSelectionCaretAt(gui.g, "left", 1, 1) && r.Selection().Text == "abcd\nabcd\na"
	})
}

func TestTextSelectionParagraphKeysInRealTerminal(t *testing.T) {
	if os.Getenv(textSelectionRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 80, 24, []string{textSelectionRealGUIEnv + "=1"}, true)
		return
	}
	r, _ := chapterModalReaderFromRows(t, nil, 0)
	r.Reader.SetBook(&book.Book{Contents: []book.Block{
		{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "one"}}},
		{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "two"}}},
		{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "three"}}},
	}}, history.Position{})
	gui := startChapterModalGUI(t, r)
	wait := func(label string, ready func() bool) { waitTextSelectionGUI(t, gui, label, ready) }
	wait("three short paragraphs rendered", func() bool { return strings.Contains(realGUIFrameText(gui.g, "left"), "three") })

	gui.send(t, "v]}", "place the anchor at the first paragraph end and extend to the second")
	wait("second paragraph is selected", func() bool {
		state := r.Selection()
		return state.Text == "two" && textSelectionCaretAt(gui.g, "left", state.Column, state.Row) &&
			textSelectionReverseCells(gui.g, "left", state.Column-3, state.Row) == "two"
	})
	gui.send(t, "{{", "extend backward past the anchor by paragraph")
	wait("first paragraph is selected", func() bool {
		state := r.Selection()
		return state.Row == 0 && state.Text == "one" &&
			textSelectionCaretAt(gui.g, "left", state.Column, 0)
	})
	gui.send(t, "[]", "plain bracket jumps clear the previous range")
	wait("caret at first paragraph end", func() bool {
		state := r.Selection()
		return state.Row == 0 && state.Column == 5 && state.Text == "" && textSelectionCaretAt(gui.g, "left", 5, 0)
	})
	gui.send(t, "][", "move to the second paragraph end and then to its start")
	wait("caret at second paragraph start", func() bool {
		state := r.Selection()
		return state.Row == 2 && state.Column == 2 && state.Text == "" && textSelectionCaretAt(gui.g, "left", 2, 2)
	})
	gui.send(t, "[", "jump from the second paragraph start to the first start")
	wait("caret at first paragraph start", func() bool {
		state := r.Selection()
		return state.Row == 0 && state.Column == 2 && state.Text == "" && textSelectionCaretAt(gui.g, "left", 2, 0)
	})
	gui.send(t, "]][]", "move to the second paragraph start and then to its end")
	wait("caret at second paragraph end", func() bool {
		state := r.Selection()
		return state.Row == 2 && state.Column == 5 && state.Text == "" && textSelectionCaretAt(gui.g, "left", 5, 2)
	})
	gui.send(t, "]", "jump from the second paragraph end to the third end")
	wait("caret at third paragraph end", func() bool {
		state := r.Selection()
		return state.Row == 4 && state.Column == 7 && state.Text == "" && textSelectionCaretAt(gui.g, "left", 7, 4)
	})
}

func TestTextSelectionLineKeysInRealTerminal(t *testing.T) {
	if os.Getenv(textSelectionRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 80, 24, []string{textSelectionRealGUIEnv + "=1"}, true)
		return
	}
	r, saves := chapterModalReaderFromRows(t, nil, 0)
	r.Reader.SetBook(&book.Book{Contents: []book.Block{
		{Kind: book.Paragraph, Inlines: []book.Inline{{Text: strings.Repeat("a", 34) + " 界e\u0301nd"}}},
	}}, history.Position{})
	gui := startChapterModalGUI(t, r)
	wait := func(label string, ready func() bool) { waitTextSelectionGUI(t, gui, label, ready) }
	plainReading := func() bool {
		return !r.Selecting() && !gui.g.Cursor && chapterCurrentViewName(gui.g) == "status" &&
			r.CurrentPage == 1 && len(saves.snapshot()) == 0
	}
	wait("plain reading and the wrapped paragraph", func() bool {
		return plainReading() && strings.Contains(realGUIFrameText(gui.g, "left"), "e\u0301nd")
	})
	const (
		home      = "\x1bOH"
		end       = "\x1bOF"
		shiftHome = "\x1b[1;2H"
		shiftEnd  = "\x1b[1;2F"
	)
	gui.send(t, home+end+shiftHome+shiftEnd, "line keys before entering selection")
	wait("line keys leave ordinary reading in place", plainReading)

	gui.send(t, "v"+chapterModalDown+home+chapterModalRight, "move past the first grapheme on the wrapped row")
	caret := func(column int, text string) func() bool {
		return func() bool {
			return r.Selection().Text == text && textSelectionCaretAt(gui.g, "left", column, 1) &&
				r.CurrentPage == 1 && len(saves.snapshot()) == 0
		}
	}
	wait("anchor after the wide grapheme", caret(2, ""))
	gui.send(t, shiftEnd, "extend to the end of the current row")
	wait("combining grapheme and remaining row are selected", caret(6, "e\u0301nd"))
	gui.send(t, "\x1b[1;5H\x1b[1;4F", "send Ctrl+Home and Alt+Shift+End")
	wait("other modifiers leave the range in place", caret(6, "e\u0301nd"))
	gui.send(t, shiftHome, "extend to the start using the same anchor")
	wait("only the wide grapheme is selected", caret(0, "界"))
	gui.send(t, end, "move to the row end and clear the range")
	wait("caret at the row end without a range", caret(6, ""))
	gui.send(t, home, "move back to the row start")
	wait("caret at the row start", caret(0, ""))

	gui.send(t, chapterModalEsc, "leave selection")
	gui.send(t, home+end+shiftHome+shiftEnd, "line keys after leaving selection")
	wait("line keys leave ordinary reading in place after selection", plainReading)
}

func TestTextSelectionModifiedTerminalKeysPreserveMode(t *testing.T) {
	if os.Getenv(textSelectionRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 80, 24, []string{textSelectionRealGUIEnv + "=1"}, true)
		return
	}
	gui, r, saves := textSelectionGUI(t, true)
	wait := func(label string, ready func() bool) { waitTextSelectionGUI(t, gui, label, ready) }
	wait("first full spread", func() bool { return r.CurrentPage == 1 && r.TotalPages >= 3 })
	gui.send(t, "v", "enter selection")
	writeRealGUIInput(t, gui.master, "\x1b[6;", "first fragment of Ctrl+PageDown")
	time.Sleep(10 * time.Millisecond)
	gui.send(t, "5~\x1b[1;5H\x1b[1;6P\x1b[5;2~", "finish Ctrl+PageDown and ignore other modified shortcuts")
	wait("modified keys leave selection active", func() bool {
		return textSelectionCaretAt(gui.g, "left", 0, 0) && r.CurrentPage == 1 && len(saves.snapshot()) == 0
	})
	writeRealGUIInput(t, gui.master, "\x1bO", "first fragment of rxvt Ctrl+Right")
	time.Sleep(10 * time.Millisecond)
	gui.send(t, "c\x1b[c", "finish rxvt Ctrl+Right, then extend with rxvt Shift+Right")
	wait("rxvt word jump and extension", func() bool {
		return textSelectionCaretAt(gui.g, "left", 1, 1) && r.Selection().Text == "a"
	})
	gui.send(t, "\x1bOd\x1bOb\x1bOa", "rxvt Ctrl+Left, Ctrl+Down, and Ctrl+Up")
	wait("rxvt Ctrl arrows return to the start of the second row", func() bool {
		return textSelectionCaretAt(gui.g, "left", 0, 1) && r.Selection().Text == ""
	})

	writeRealGUIInput(t, gui.master, chapterModalEsc+"q", "leave selection and quit in one event batch")
	select {
	case <-gui.loop.done:
		if !errors.Is(gui.loop.err, gocui.ErrQuit) {
			t.Fatalf("quit returned %v", gui.loop.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Esc followed by q did not quit")
	}
}

func TestTextSelectionIgnoresApplicationKeypad(t *testing.T) {
	if os.Getenv(textSelectionRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 80, 24, []string{textSelectionRealGUIEnv + "=1"}, true)
		return
	}
	gui, r, saves := textSelectionGUI(t, true)
	wait := func(label string, ready func() bool) { waitTextSelectionGUI(t, gui, label, ready) }
	wait("first full spread", func() bool { return r.CurrentPage == 1 && r.TotalPages >= 3 })
	gui.send(t, "v", "enter selection")
	writeRealGUIInput(t, gui.master, "\x1bO", "first fragment of keypad 1")
	time.Sleep(10 * time.Millisecond)
	gui.send(t, "q\x1bOk\x1bOo\x1bOM\x1b[1;2C", "finish keypad 1, send operators and Enter, then extend the selection")
	wait("keypad does not leak ordinary shortcuts or exit selection", func() bool {
		return textSelectionCaretAt(gui.g, "left", 1, 0) && r.Selection().Text == "a" &&
			r.CurrentPage == 1 && len(saves.snapshot()) == 0
	})
	writeRealGUIInput(t, gui.master, chapterModalEsc+"q", "leave selection and quit in one event batch")
	select {
	case <-gui.loop.done:
		if !errors.Is(gui.loop.err, gocui.ErrQuit) {
			t.Fatalf("quit returned %v", gui.loop.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Esc followed by q did not quit")
	}
}

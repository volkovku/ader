//go:build linux

package tui

import (
	"os"
	"strings"
	"testing"
	"time"

	"ader/internal/piper"
	"ader/internal/tts"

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
	gui.send(t, chapterModalRight+chapterModalPgDn+"j?ctol", "ordinary shortcuts in selection")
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

	gui.send(t, "v", "restart selection before resize")
	wait("caret before resize", func() bool { return textSelectionCaretAt(gui.g, "left", 0, 0) })
	if err := unix.IoctlSetWinsize(int(os.Stdin.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Col: 82, Row: 25}); err != nil {
		t.Fatalf("resize terminal: %v", err)
	}
	wait("resize exits without saving progress", func() bool {
		width, _ := gui.g.Size()
		return width == 82 && !gui.g.Cursor && chapterCurrentViewName(gui.g) == "status" && len(saves.snapshot()) == 1
	})
	gui.send(t, "lv"+strings.Repeat(chapterModalDown, 25), "open selection and move in one batch")
	wait("same-batch movement clamps on left page", func() bool {
		if r.Visible != 1 || r.CurrentPage < 1 {
			return false
		}
		lastY := r.PageStarts[r.CurrentPage] - r.PageStarts[r.CurrentPage-1] - 1
		return textSelectionCaretAt(gui.g, "left", 0, lastY) &&
			!chapterViewPresent(gui.g, "right") && len(saves.snapshot()) == 1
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

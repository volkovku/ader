//go:build linux

package tui

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"ader/internal/book"
	"ader/internal/tui/ui"
	"ader/internal/tui/ui/uitest"

	"github.com/jroimartin/gocui"
	"github.com/nsf/termbox-go"
)

const (
	copyNoticeExpectedText = "Text copied to clipboard"
	copyNoticeNarrowWidth  = 29
)

var copyNoticeExpectedRows = func() [3]string {
	edge := strings.Repeat("─", len(copyNoticeExpectedText)+4)
	return [3]string{"╭" + edge + "╮", "│  " + copyNoticeExpectedText + "  │", "╰" + edge + "╯"}
}()

func copyNoticeTextVisible() bool {
	var frame strings.Builder
	for _, cell := range termbox.CellBuffer() {
		frame.WriteRune(cell.Ch)
	}
	return strings.Contains(frame.String(), "Text copied")
}

func copyNoticeCellsMatch(fg, bg int) bool {
	w, h := termbox.Size()
	width := utf8.RuneCountInString(copyNoticeExpectedRows[0])
	if w < width || h < len(copyNoticeExpectedRows) {
		return false
	}
	cells := termbox.CellBuffer()
	start := (h/2-1)*w + (w-width)/2
	for row, text := range copyNoticeExpectedRows {
		i := start + row*w
		for _, ch := range text {
			cell := cells[i]
			if cell.Ch != ch || cell.Fg != termbox.Attribute(fg+1) || cell.Bg != termbox.Attribute(bg+1) {
				return false
			}
			i++
		}
	}
	return true
}

func TestCopyNoticeNativeGraphics(t *testing.T) {
	if os.Getenv(textSelectionRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 80, 24, []string{textSelectionRealGUIEnv + "=1"}, true)
		return
	}
	dir := clipboardHelper(t, "xclip")
	r, _ := chapterModalReaderFromRows(t, []SourceLine{
		{Text: "abcd"},
		{ImageOnly: true, Images: []string{"banner", "illustration"}},
	}, 0)
	r.Spread = false
	pngResource := func(w, h int) book.Resource {
		var out bytes.Buffer
		if err := png.Encode(&out, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
			t.Fatal(err)
		}
		return book.Resource{Data: out.Bytes()}
	}
	r.Images = ReadImageSizes(map[string]book.Resource{
		"banner": pngResource(80, 2), "illustration": pngResource(40, 10),
	})
	var out bytes.Buffer
	terminal := terminalForTest(r)
	terminal.readerView.Graphics = &TerminalGraphics{Out: &out}
	replacementDispatched := false
	replacementRendered := make(chan struct{})
	gui := startChapterModalTerminal(t, terminal, func(*gocui.Gui) {
		if replacementDispatched {
			replacementDispatched = false
			close(replacementRendered)
		}
	})
	wait := func(label string, ready func() bool) { waitRealGUI(t, gui.g, gui.loop, label, ready) }
	reading := func() bool { return chapterCurrentViewName(gui.g) == "status" && !gui.g.Cursor && !r.Selecting() }
	wait("reader and both native illustrations", func() bool {
		return reading() && strings.Count(out.String(), "\x1b_Ga=T") == 2
	})
	realGUIUpdate(t, gui.g, gui.loop, "capture notice transition commands", func() bool { out.Reset(); return true })
	gui.send(t, "v\x1b[1;2Cc", "copy in single-reader layout")
	wait("only the banner is placed while centered notice overlaps the illustration", func() bool {
		commands := out.String()
		return reading() && copyNoticeCellsMatch(223, 237) && strings.Count(commands, "\x1b_Ga=T") == 1 &&
			strings.Count(commands, "\x1b_Ga=d") == 2 && strings.Contains(commands, ",r=1,")
	})

	// A single PTY write can still span multiple frames. Dispatch the normal
	// reader bindings in one GUI update to guarantee no intermediate flush.
	if err := realGUIUpdate(t, gui.g, gui.loop, "replace notice within one GUI update", func() error {
		out.Reset()
		for _, input := range []struct {
			key any
			mod gocui.Modifier
		}{
			{'v', gocui.ModNone},
			{gocui.KeyArrowRight, gocui.ModNone},
			{gocui.KeyArrowRight, gocui.ModShift},
			{'c', gocui.ModNone},
		} {
			keys := terminal.bindings.keys[readerRoute]
			i := slices.IndexFunc(keys, func(binding routeKey) bool {
				return binding.view == "" && binding.key == input.key && binding.mod == input.mod
			})
			if i < 0 {
				return fmt.Errorf("no reader binding for %v with modifier %v", input.key, input.mod)
			}
			if err := keys[i].handler(gui.g, gui.g.CurrentView()); err != nil {
				return err
			}
		}
		replacementDispatched = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-replacementRendered:
	case <-gui.loop.done:
		t.Fatalf("MainLoop stopped before rendering replacement: %v", gui.loop.err)
	case <-time.After(5 * time.Second):
		t.Fatal("no managed layout after replacement")
	}
	if got := clipboardFixtureFile(t, dir, "payload"); got != "b" {
		t.Fatalf("second clipboard payload = %q, want b", got)
	}
	wait("replacement notice stays centered", func() bool { return reading() && copyNoticeCellsMatch(223, 237) })
	if commands := realGUIUpdate(t, gui.g, gui.loop, "read replacement notice commands", out.String); commands != "" {
		t.Fatalf("replacing a still-visible notice disturbed native graphics: %q", commands)
	}

	realGUIUpdate(t, gui.g, gui.loop, "capture restored image commands", func() bool { out.Reset(); return true })
	gui.send(t, "v", "dismiss notice by starting a selection")
	wait("both native illustrations return after dismissal", func() bool {
		return !copyNoticeTextVisible() && textSelectionCaretAt(gui.g, "left", 0, 0) &&
			strings.Count(out.String(), "\x1b_Ga=T") == 2
	})

	gui.send(t, chapterModalEsc, "leave selection before resizing")
	setRealGUITerminalSize(t, copyNoticeNarrowWidth, 24)
	wait("narrow reader laid out", func() bool { return r.Width == copyNoticeNarrowWidth && reading() })
	gui.send(t, "v"+strings.Repeat(chapterModalRight, 3)+"\x1b[1;2Cc", "copy a different character where confirmation does not fit")
	if got := clipboardFixtureFile(t, dir, "payload"); got != "d" {
		t.Fatalf("narrow reader clipboard = %q, want d", got)
	}
	wait("narrow reader keeps focus and shows no clipped confirmation", func() bool {
		return reading() && !copyNoticeTextVisible()
	})
}

func TestCopyNoticeWideUnderlay(t *testing.T) {
	checkCopyNoticeCellBoundary(t, "0")
}

func TestCopyNoticeEastAsianWidth(t *testing.T) {
	checkCopyNoticeCellBoundary(t, "1")
}

func checkCopyNoticeCellBoundary(t *testing.T, eastAsianWidth string) {
	t.Helper()
	const columns = 40
	if os.Getenv(textSelectionRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), columns, 24, []string{textSelectionRealGUIEnv + "=1", "RUNEWIDTH_EASTASIAN=" + eastAsianWidth}, true)
		return
	}
	clipboardHelper(t, "xclip")
	rows := make([]SourceLine, 20)
	for i := range rows {
		rows[i] = SourceLine{Text: "abcd", Preformatted: true}
	}
	rows[10].Text = "界abc"
	r, _ := chapterModalReaderFromRows(t, rows, 0)
	Themes[r.themeIndex].PagePadding.Left = 0
	gui := startChapterModalGUI(t, r)
	wait := func(label string, ready func() bool) { waitRealGUI(t, gui.g, gui.loop, label, ready) }
	// At 40 columns the panel starts at x=5, inside the book glyph at x=4.
	wideGlyphCell := func() rune { return termbox.CellBuffer()[12*columns+4].Ch }
	wait("reader layout with wide book glyph", func() bool {
		return chapterCurrentViewName(gui.g) == "status" && wideGlyphCell() == '界'
	})
	gui.send(t, "v\x1b[1;2Cc", "copy in the narrow terminal")
	snapshot := realGUIUpdate(t, gui.g, gui.loop, "read the painted row and its neighbor", func() struct {
		centered bool
		neighbor rune
	} {
		return struct {
			centered bool
			neighbor rune
		}{copyNoticeCellsMatch(223, 237), wideGlyphCell()}
	})
	if !snapshot.centered {
		t.Fatalf("%d-column confirmation did not paint the exact centered text cells", columns)
	}
	if snapshot.neighbor != ' ' {
		t.Fatalf("wide underlay crossing panel boundary: left cell = %q, want space", snapshot.neighbor)
	}
	gui.send(t, "v", "dismiss the notice")
	wait("wide book glyph is restored after dismissal", func() bool { return wideGlyphCell() == '界' && !copyNoticeTextVisible() })
}

type copyNoticeFrame struct {
	at            time.Time
	width, height int
	fg, bg        gocui.Attribute
	visible       bool
	selecting     bool
	diagnostic    string
}

func (f copyNoticeFrame) contrast() int {
	distance := 0
	for i, fg := range ui.XtermPalette[f.fg-1] {
		d := fg - ui.XtermPalette[f.bg-1][i]
		distance += d * d
	}
	return distance
}

func observeCopyNotice(t *testing.T, r *AppPresenter, clipboardDir string) (*chapterModalGUI, func(string, func(copyNoticeFrame) bool) copyNoticeFrame, func(time.Duration) copyNoticeFrame) {
	t.Helper()
	var clock uitest.Clock
	var applied time.Time
	terminal := terminalForTest(r)
	terminal.notice.Clock = &clock
	frames := make(chan copyNoticeFrame, 128)
	gui := startChapterModalTerminal(t, terminal, func(g *gocui.Gui) {
		w, h := g.Size()
		frame := copyNoticeFrame{
			at: applied, width: w, height: h,
			selecting: r.Selecting(), diagnostic: r.SelectionDiagnostic(),
		}
		v, err := g.ViewByPosition(w/2, h/2)
		if err == nil && slices.Equal(v.BufferLines(), copyNoticeExpectedRows[:]) {
			frame.visible, frame.fg, frame.bg = true, v.FgColor, v.BgColor
		}
		frames <- frame
	})
	gui.cleanup = r.Close
	// Keep the last transition even if no layout follows the next input.
	var recent []copyNoticeFrame
	await := func(label string, match func(copyNoticeFrame) bool) copyNoticeFrame {
		t.Helper()
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		for {
			select {
			case frame := <-frames:
				recent = append(recent, frame)
				if len(recent) > 8 {
					recent = recent[1:]
				}
				if match(frame) {
					return frame
				}
			case <-gui.loop.done:
				t.Fatalf("%s: MainLoop stopped: %v", label, gui.loop.err)
			case <-timer.C:
				calls := strings.Count(clipboardFixtureFile(t, clipboardDir, "calls"), "\n")
				t.Logf("clipboard attempts = %d, recent frames on the notice clock", calls)
				for _, f := range recent {
					t.Logf("%v %dx%d visible=%t fg=%d bg=%d selecting=%t diagnostic=%q",
						f.at.Sub(time.Time{}), f.width, f.height, f.visible, f.fg, f.bg, f.selecting, f.diagnostic)
				}
				t.Fatalf("timed out waiting for %s", label)
			}
		}
	}
	await("first reader layout", func(f copyNoticeFrame) bool { return !f.visible })
	advance := func(d time.Duration) copyNoticeFrame {
		t.Helper()
		at := realGUIUpdate(t, gui.g, gui.loop, "advance notice clock", func() time.Time {
			clock.Advance(d)
			now := clock.Now()
			// Tag the frame only after the UI consumes all due timer updates.
			r.post(func() { applied = now })
			return now
		})
		return await("redraw after timer updates", func(f copyNoticeFrame) bool { return f.at == at })
	}
	return gui, await, advance
}

func checkCopyNoticeFade(t *testing.T, first copyNoticeFrame, advance func(time.Duration) copyNoticeFrame) {
	t.Helper()
	if f := advance(999 * time.Millisecond); !f.visible || f.fg != first.fg || f.bg != first.bg {
		t.Fatal("confirmation faded before its readable hold")
	}
	last, dimmed := first.contrast(), 0
	for step := 0; step < 5; step++ {
		delay := 100 * time.Millisecond
		if step == 0 {
			delay = time.Millisecond
		}
		f := advance(delay)
		if !f.visible {
			t.Fatalf("notice disappeared during fade step %d", step+1)
		}
		contrast := f.contrast()
		if contrast > last {
			t.Fatalf("fade increased contrast from %d to %d", last, contrast)
		}
		if contrast < last {
			dimmed++
		}
		last = contrast
	}
	if dimmed < 3 {
		t.Fatalf("saw only %d dimming steps", dimmed)
	}
	if !advance(99*time.Millisecond).visible || advance(time.Millisecond).visible {
		t.Fatal("notice should expire exactly 1500 ms after it appeared")
	}
}

func TestCopyNoticeLightFade(t *testing.T) {
	if os.Getenv(textSelectionRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 80, 24, []string{textSelectionRealGUIEnv + "=1"}, true)
		return
	}
	dir := clipboardHelper(t, "xclip")
	r, _ := chapterModalReaderFromRows(t, []SourceLine{{Text: "abcd"}}, 0)
	r.themeIndex = ThemeIndexForID("gruvbox-light")
	gui, await, advance := observeCopyNotice(t, r, dir)
	writeRealGUIInput(t, gui.master, "v\x1b[1;2Cc", "show light-theme confirmation and leave idle")
	first := await("readable Gruvbox Light colors", func(f copyNoticeFrame) bool {
		return f.visible && f.fg == 238 && f.bg == 224
	})
	checkCopyNoticeFade(t, first, advance)
}

func TestCopyNoticeAnimation(t *testing.T) {
	if os.Getenv(textSelectionRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 80, 24, []string{textSelectionRealGUIEnv + "=1"}, true)
		return
	}
	// The rapid copies below use identical text. X11 readback can match
	// the previous owner while two helpers still share the pending file.
	// Use a synchronous clipboard fixture to isolate the notice timing.
	dir := clipboardHelper(t, "wl-copy")
	t.Setenv("WAYLAND_DISPLAY", "ader-test-wayland")
	rows := make([]SourceLine, 30)
	for i := range rows {
		rows[i] = SourceLine{Text: strings.Repeat("underlay ", 7), Preformatted: true}
	}
	r, _ := chapterModalReaderFromRows(t, rows, 0)
	r.Spread = false
	gui, await, advance := observeCopyNotice(t, r, dir)
	coveredCells := func() []termbox.Cell {
		w, h := termbox.Size()
		width := utf8.RuneCountInString(copyNoticeExpectedRows[0])
		start := (h/2-1)*w + (w-width)/2
		cells := termbox.CellBuffer()
		result := make([]termbox.Cell, 0, width*len(copyNoticeExpectedRows))
		for row := range copyNoticeExpectedRows {
			i := start + row*w
			result = append(result, cells[i:i+width]...)
		}
		return result
	}
	underlay := realGUIUpdate(t, gui.g, gui.loop, "capture reader cells under notice and border", coveredCells)
	if !slices.ContainsFunc(underlay, func(c termbox.Cell) bool { return c.Ch == 'u' }) {
		t.Fatal("fixture did not render text under the notice")
	}
	full := func(f copyNoticeFrame) bool { return f.visible && f.fg == 224 && f.bg == 238 }
	const copyKeys = "v\x1b[1;2Cc"
	writeRealGUIInput(t, gui.master, copyKeys, "show confirmation and leave terminal idle")
	first := await("confirmation", full)
	checkCopyNoticeFade(t, first, advance)
	restored := realGUIUpdate(t, gui.g, gui.loop, "inspect restored reader cells", coveredCells)
	if !slices.Equal(restored, underlay) {
		t.Fatal("underlying glyphs or colors were not restored")
	}

	writeRealGUIInput(t, gui.master, copyKeys, "start older confirmation")
	await("older confirmation", full)
	if faded := advance(time.Second); !faded.visible || full(faded) {
		t.Fatal("older confirmation did not start fading")
	}
	gui.send(t, copyKeys+copyKeys, "make two rapid copies during the old fade")
	await("fresh confirmation", full)
	if got := strings.Count(clipboardFixtureFile(t, dir, "calls"), "\n"); got != 4 {
		t.Fatalf("clipboard attempts = %d, want 4", got)
	}
	setRealGUITerminalSize(t, copyNoticeNarrowWidth, 20)
	await("narrow terminal hides active confirmation", func(f copyNoticeFrame) bool { return f.width == copyNoticeNarrowWidth && !f.visible })
	setRealGUITerminalSize(t, 77, 21)
	await("restore and recenter active confirmation", func(f copyNoticeFrame) bool { return f.width == 77 && f.height == 21 && full(f) })
	if !realGUIUpdate(t, gui.g, gui.loop, "inspect recentered painted cells", func() bool { return copyNoticeCellsMatch(223, 237) }) {
		t.Fatal("resized confirmation was not centered in terminal cells")
	}
	if !full(advance(999 * time.Millisecond)) {
		t.Fatal("older confirmation advanced or removed the fresh one")
	}
	if firstFade := advance(time.Millisecond); !firstFade.visible || full(firstFade) {
		t.Fatal("fresh confirmation did not start fading after its own hold")
	}
	setRealGUITerminalSize(t, copyNoticeNarrowWidth, 20)
	await("hide during fade", func(f copyNoticeFrame) bool { return f.width == copyNoticeNarrowWidth && !f.visible })
	if advance(500 * time.Millisecond).visible {
		t.Fatal("notice visible on narrow terminal at expiry")
	}
	setRealGUITerminalSize(t, 80, 24)
	await("expired confirmation is not resurrected by resize", func(f copyNoticeFrame) bool { return f.width == 80 && !f.visible })

	writeRealGUIInput(t, gui.master, copyKeys, "copy just before quitting")
	await("confirmation before quit", full)
	writeRealGUIInput(t, gui.master, "q", "quit with confirmation visible")
	select {
	case <-gui.loop.done:
		if !errors.Is(gui.loop.err, gocui.ErrQuit) {
			t.Fatalf("quit returned %v", gui.loop.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("visible confirmation consumed quit key")
	}
}

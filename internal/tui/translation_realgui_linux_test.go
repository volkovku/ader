//go:build linux

package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"ader/internal/piper"
	"ader/internal/tts"
	"ader/internal/tui/translation"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
	"github.com/nsf/termbox-go"
	"golang.org/x/sys/unix"
)

const translationRealGUIEnv = "ADER_TUI_TRANSLATION_REAL_GUI"

func TestTranslationFromReaderSelection(t *testing.T) {
	if os.Getenv(translationRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 80, 24, []string{translationRealGUIEnv + "=1"}, true)
		return
	}
	dir := clipboardHelper(t, "xclip")
	rows := make([]SourceLine, 100)
	for i := range rows {
		rows[i].Text = "a 界"
	}
	r, _ := chapterModalReaderFromRows(t, rows, 0)
	calls := make(chan string, 3)
	r.translate = func(_ context.Context, text string) (translation.Result, error) {
		calls <- text
		return translation.Result{Text: "Перевод", Source: "en", Target: "ru"}, nil
	}
	gui := startChapterModalGUI(t, r)
	wait := func(label string, ready func() bool) { waitRealGUI(t, gui.g, gui.loop, label, ready) }
	wait("first full spread", func() bool { return r.CurrentPage == 1 && r.TotalPages >= 5 })

	gui.send(t, "t", "ordinary t")
	wait("Themes opens in reading mode", func() bool { return chapterCurrentViewName(gui.g) == ThemePickerPane })
	gui.send(t, chapterModalEsc+"е", "Russian key in reading mode")
	wait("Russian alias leaves reading mode unchanged", func() bool { return chapterCurrentViewName(gui.g) == "status" })

	gui.send(t, "v"+chapterModalRight+"\x1b[1;2Ct", "translate a selected space")
	if paintedCells(t, gui)[0].Fg != termbox.Attribute(r.activeTheme().PageBorder) {
		t.Fatal("selection alone dimmed the page")
	}
	wait("blank selection keeps its caret", func() bool {
		return textSelectionCaretAt(gui.g, "left", 2, 0) && r.Selection().Text == " "
	})
	checkNoTranslationRequest(t, calls)
	gui.send(t, chapterModalEsc, "leave blank selection")

	count := realGUIUpdate(t, gui.g, gui.loop, "measure first spread", func() int { return r.PageStarts[2] })
	want := strings.Repeat("a 界\n", count) + "a"
	gui.send(t, "vv"+strings.Repeat(chapterModalDown, count)+chapterModalRight+"vtv", "extend, toggle off, translate and send v to the dialog")
	wait("translation takes focus and renders the result", func() bool {
		return chapterCurrentViewName(gui.g) == translation.TranslationPane && !gui.g.Cursor &&
			strings.Contains(realGUIFrameText(gui.g, translation.TranslationPane), "Перевод") &&
			strings.Contains(realGUIFrameText(gui.g, translation.TranslationPane+"-frame"), "en → ru")
	})
	checkTranslationRequest(t, calls, want)
	translated := paintedCells(t, gui)
	if translated[0].Fg == termbox.Attribute(r.activeTheme().PageBorder) ||
		translated[2*80+2].Fg != termbox.Attribute(r.activeTheme().FocusColor) {
		t.Fatal("Translation should dim the reader and retain its frame colors")
	}

	gui.send(t, chapterModalEsc, "close the translation")
	wait("return to the same selection and caret", func() bool {
		return r.CurrentPage == 3 && textSelectionCaretAt(gui.g, "left", 1, 0) && r.Selection().Text == want
	})
	gui.send(t, "vе", "toggle on and translate on the Russian layout")
	wait("Russian alias opens Translation", func() bool {
		return chapterCurrentViewName(gui.g) == translation.TranslationPane &&
			strings.Contains(realGUIFrameText(gui.g, translation.TranslationPane), "Перевод")
	})
	checkTranslationRequest(t, calls, want)

	gui.send(t, chapterModalEsc+chapterModalRight+"c", "close Translation, extend and copy in one batch")
	want += " "
	wait("copy completes normally", func() bool { return chapterCurrentViewName(gui.g) == "status" && !r.Selecting() })
	if paintedCells(t, gui)[0].Fg != termbox.Attribute(r.activeTheme().PageBorder) {
		t.Fatal("copy notice dimmed the reader")
	}
	if got := clipboardFixtureFile(t, dir, "payload"); got != want {
		t.Fatalf("clipboard = %q, want %q", got, want)
	}
	checkNoTranslationRequest(t, calls)
}

func TestTranslationSelectionLength(t *testing.T) {
	if os.Getenv(translationRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 80, 24, []string{translationRealGUIEnv + "=1"}, true)
		return
	}
	// The first 5,000 code points occupy more than 5,000 bytes.
	want := "界" + strings.Repeat(" x", 2499) + "界"
	r, _ := chapterModalReaderFromRows(t, []SourceLine{{Text: want + "界", Paragraph: true}}, 0)
	calls := make(chan string, 2)
	r.translate = func(_ context.Context, text string) (translation.Result, error) {
		calls <- text
		return translation.Result{Text: "Result", Source: "en", Target: "ru"}, nil
	}
	gui := startChapterModalGUI(t, r)
	gui.send(t, "v}t", "translate 5,001 code points")
	waitRealGUI(t, gui.g, gui.loop, "oversized selection is retained", func() bool {
		return r.Selecting() && gui.g.Cursor &&
			strings.Contains(realGUIFrameText(gui.g, "book-status"), "Shorten selection to 5,000")
	})
	checkNoTranslationRequest(t, calls)

	gui.send(t, "\x1b[1;2Dt", "shorten selection to 5,000 code points and translate")
	waitRealGUI(t, gui.g, gui.loop, "selection at the limit is translated", func() bool {
		return chapterCurrentViewName(gui.g) == translation.TranslationPane &&
			strings.Contains(realGUIFrameText(gui.g, translation.TranslationPane), "Result")
	})
	checkTranslationRequest(t, calls, want)
}

func checkTranslationRequest(t *testing.T, calls <-chan string, want string) {
	t.Helper()
	select {
	case got := <-calls:
		if got != want {
			t.Fatalf("translated text has %d bytes, want %d", len(got), len(want))
		}
	default:
		t.Fatal("translation did not receive the selected text")
	}
}

func checkNoTranslationRequest(t *testing.T, calls <-chan string) {
	t.Helper()
	select {
	case got := <-calls:
		t.Fatalf("unexpected translation request with %d bytes", len(got))
	default:
	}
}

func TestTranslationPreservesSourceLayout(t *testing.T) {
	if os.Getenv(translationRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 32, 24, []string{translationRealGUIEnv + "=1"}, true)
		return
	}
	rows := []SourceLine{
		{Text: "heading", Chapter: true, ChapterStart: true, ChapterEnd: true},
		{Text: "body source", Paragraph: true, IndentFirstLine: true},
		{},
		{Text: "quoted", Paragraph: true, Quotation: true, Inset: 3},
		{Text: "listed ending", Paragraph: true, Bullet: true, Inset: 3, SpaceBefore: true},
	}
	r, _ := chapterModalReaderFromRows(t, rows, 0)
	r.Reader.Spread = false
	Themes[r.themeIndex].Chapter = ui.ChapterStyle{Alignment: ui.AlignCenter}
	calls := make(chan string, 2)
	result := "Titre\naa 界界 bb cccccccccccccccc\n\nQuote\nList"
	fallback := "alpha\u00a0beta cc dddddddddddddddddd\n\n" + strings.Repeat("界", 15) + "  fin"
	replies := make(chan string, 2)
	replies <- result
	replies <- fallback
	r.translate = func(_ context.Context, text string) (translation.Result, error) {
		calls <- text
		return translation.Result{Text: <-replies, Source: "en", Target: "fr"}, nil
	}
	gui := startChapterModalGUI(t, r)
	pane := func() string { return realGUIFrameText(gui.g, translation.TranslationPane) }
	wait := func(label string, ready func() bool) { waitRealGUI(t, gui.g, gui.loop, label, ready) }
	wait("reader is focused", func() bool { return chapterCurrentViewName(gui.g) == "status" })
	gui.send(t, "v"+chapterModalRight+strings.Repeat("\x1b[1;2C", 34)+"t", "translate from part of the heading through part of a list item")
	wait("translated source block layout", func() bool { return strings.Contains(pane(), "List") })
	wantRequest := "eading\nbody source\n\nquoted\nlisted"
	if got := <-calls; got != wantRequest {
		t.Fatalf("translation request = %q, want %q", got, wantRequest)
	}
	want := strings.Join([]string{
		strings.Repeat(" ", 11) + "Titre",
		"  aa" + strings.Repeat(" ", 9) + "界 界 " + strings.Repeat(" ", 9) + "bb",
		"cccccccccccccccc", " ", "   Quote", " ", " - List",
	}, "\n")
	if got := realGUIUpdate(t, gui.g, gui.loop, "read translated blocks", pane); got != want {
		t.Fatalf("translation layout = %q, want %q", got, want)
	}
	gui.send(t, chapterModalEsc+"t", "open the translation with changed paragraph boundaries")
	wait("alternate response is visible", func() bool { return strings.Contains(pane(), "fin") })
	if got := <-calls; got != wantRequest {
		t.Fatalf("fallback request = %q, want %q", got, wantRequest)
	}
	want = strings.Join([]string{
		"  alpha\u00a0beta" + strings.Repeat(" ", 14) + "cc",
		"dddddddddddddddddd", " ", strings.Repeat("界 ", 15), "fin",
	}, "\n")
	if got := realGUIUpdate(t, gui.g, gui.loop, "read unmatched translated lines", pane); got != want {
		t.Fatalf("fallback layout = %q, want %q", got, want)
	}
}

func TestTranslationModalRetryScrollAndQuit(t *testing.T) {
	if os.Getenv(translationRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 80, 24, []string{translationRealGUIEnv + "=1"}, true)
		return
	}
	gui, r, requests := startControlledTranslation(t)
	wait := func(label string, ready func() bool) { waitRealGUI(t, gui.g, gui.loop, label, ready) }
	pane := func() string { return realGUIFrameText(gui.g, translation.TranslationPane) }
	frame := func() string { return realGUIFrameText(gui.g, translation.TranslationPane+"-frame") }

	gui.send(t, "v\x1b[1;2Cttе", "open translation and repeat translation keys in one batch")
	wait("translation stays focused while loading", func() bool {
		return chapterCurrentViewName(gui.g) == translation.TranslationPane && strings.Contains(pane(), "Translating")
	})
	first := nextTranslationAttempt(t, requests, "a")
	checkTranslationAnimation(t, gui)
	gui.send(t, "tе"+chapterModalEnter+chapterModalRight+"q", "unrelated keys during loading")
	checkNoTranslationAttempt(t, requests)
	first.reply <- translationReply{err: context.DeadlineExceeded}
	wait("network timeout allows retry", func() bool {
		return strings.Contains(pane(), "timed out") && strings.Contains(frame(), "Retry")
	})
	gui.send(t, chapterModalEnter+chapterModalEnter, "retry the failed request with two queued Enter keys")
	second := nextTranslationAttempt(t, requests, "a")
	checkTranslationAnimation(t, gui)
	checkNoTranslationAttempt(t, requests)
	second.reply <- translationReply{err: errors.New("Google Translate returned HTTP 429")}
	wait("service rate limit allows retry", func() bool {
		return strings.Contains(pane(), "HTTP 429") && strings.Contains(frame(), "Retry")
	})
	gui.send(t, chapterModalEnter, "retry the rate-limited request")
	third := nextTranslationAttempt(t, requests, "a")
	var text strings.Builder
	for i := 1; i < 50; i++ {
		fmt.Fprintf(&text, "Row %02d %s\n", i, strings.Repeat("界", 45))
	}
	third.reply <- translationReply{result: translation.Result{Text: text.String(), Source: "en", Target: "ru"}}
	wait("long translation starts at its first row", func() bool {
		firstRow, _, _ := strings.Cut(pane(), "\n")
		return strings.HasPrefix(firstRow, "  Row") && strings.HasSuffix(firstRow, "01") && translationOrigin(gui.g) == 0
	})
	gui.send(t, chapterModalDown, "scroll down one visual row")
	wait("Down moves the modal one visual row", func() bool { return translationOrigin(gui.g) == 1 })
	gui.send(t, chapterModalPgDn+"tе", "scroll a screen and ignore translation aliases in the modal")
	wait("Page Down scrolls the modal while reader stays in place", func() bool {
		return translationOrigin(gui.g) > 1 && r.CurrentPage == 1 && r.Selection().Text == "a"
	})
	gui.send(t, strings.Repeat(chapterModalPgDn, 20), "reach the final row")
	bottom := realGUIUpdate(t, gui.g, gui.loop, "Measure bottom of translation", func() int { return translationOrigin(gui.g) })
	gui.send(t, chapterModalPgDn, "Page Down at bottom")
	wait("scroll stops at its lower bound", func() bool { return translationOrigin(gui.g) == bottom })
	gui.send(t, strings.Repeat(chapterModalPgUp, 20), "return to the top")
	wait("Page Up reaches the top", func() bool { return translationOrigin(gui.g) == 0 })

	gui.send(t, chapterModalEsc+"t", "open a pending translation before quitting")
	quitting := nextTranslationAttempt(t, requests, "a")
	checkTranslationAnimation(t, gui)
	writeRealGUIInput(t, gui.master, "\x03", "quit with the modal Ctrl+C convention")
	select {
	case <-gui.loop.done:
		if !errors.Is(gui.loop.err, gocui.ErrQuit) {
			t.Fatalf("Ctrl+C = %v, want quit", gui.loop.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Ctrl+C did not quit from Translation")
	}
	r.Close()
	checkTranslationCancelled(t, quitting)
}

func TestTranslationCancelAndResize(t *testing.T) {
	if os.Getenv(translationRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 80, 24, []string{translationRealGUIEnv + "=1"}, true)
		return
	}
	gui, r, requests := startControlledTranslation(t)
	wait := func(label string, ready func() bool) { waitRealGUI(t, gui.g, gui.loop, label, ready) }
	pane := func() string { return realGUIFrameText(gui.g, translation.TranslationPane) }

	gui.send(t, "v\x1b[1;2Ct", "start a pending translation")
	first := nextTranslationAttempt(t, requests, "a")
	gui.send(t, chapterModalEsc+"t", "close pending Translation and start a new one in the same batch")
	checkTranslationCancelled(t, first)
	second := nextTranslationAttempt(t, requests, "a")
	second.reply <- translationReply{result: translation.Result{Text: "New result", Source: "en", Target: "ru"}}
	wait("new request renders after closing its predecessor", func() bool { return strings.Contains(pane(), "New result") })
	first.reply <- translationReply{result: translation.Result{Text: "Old result", Source: "en", Target: "ru"}}

	resize := func(width, height uint16) {
		t.Helper()
		if err := unix.IoctlSetWinsize(int(os.Stdin.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Col: width, Row: height}); err != nil {
			t.Fatalf("resize terminal: %v", err)
		}
	}
	resize(84, 25)
	wait("a fitting translation remains focused when reader selection is invalidated", func() bool {
		return r.Width == 84 && !r.Selecting() && !gui.g.Cursor &&
			chapterCurrentViewName(gui.g) == translation.TranslationPane && strings.Contains(pane(), "New result")
	})
	gui.send(t, chapterModalEsc+"t", "close Translation and dispatch queued t in reading mode")
	wait("Themes opens because resize ended the selection", func() bool {
		return chapterCurrentViewName(gui.g) == ThemePickerPane && !chapterViewPresent(gui.g, translation.TranslationPane)
	})

	gui.send(t, chapterModalEsc+"v\x1b[1;2Ct", "start another pending translation")
	third := nextTranslationAttempt(t, requests, "a")
	resize(14, 14)
	wait("undersized terminal dismisses Translation and clears the old selection", func() bool {
		return r.Width == 14 && !r.Selecting() && !gui.g.Cursor && chapterCurrentViewName(gui.g) == "status" &&
			!chapterViewPresent(gui.g, translation.TranslationPane) && !chapterViewPresent(gui.g, translation.TranslationPane+"-frame")
	})
	checkTranslationCancelled(t, third)
	third.reply <- translationReply{result: translation.Result{Text: "Dismissed result", Source: "en", Target: "ru"}}
	gui.send(t, "t", "use the reader bindings after the modal is dismissed")
	wait("late completion does not reopen the modal", func() bool {
		return chapterCurrentViewName(gui.g) == ThemePickerPane && pane() == ""
	})
}

func TestTranslationNarrowListMarker(t *testing.T) {
	if os.Getenv(translationRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 20, 12, []string{translationRealGUIEnv + "=1"}, true)
		return
	}
	r, _ := chapterModalReaderFromRows(t, []SourceLine{{Text: "abcd", Inset: 3, Bullet: true, Paragraph: true}}, 0)
	calls := make(chan string, 3)
	replies := make(chan string, 3)
	r.translate = func(_ context.Context, text string) (translation.Result, error) {
		calls <- text
		return translation.Result{Text: <-replies, Source: "en", Target: "ru"}, nil
	}
	gui := startChapterModalGUI(t, r)
	wait := func(label string, ready func() bool) { waitRealGUI(t, gui.g, gui.loop, label, ready) }
	pane := func() string { return realGUIFrameText(gui.g, translation.TranslationPane) }
	input := "v}t"
	for _, test := range []struct{ word, rendered string }{
		{"abcdefghijklmn", " - \n  abcdefghijklmn"},
		{"abcdefghijklmnop", " - \nabcdefghijklmnop"},
		{"abcdefghijklmnopqr", " - \nabcdefghijklmnopqr"},
	} {
		replies <- test.word
		gui.send(t, input, "translate a list item with a long first word")
		wait("translated list item", func() bool { return strings.Contains(pane(), test.word) })
		checkTranslationRequest(t, calls, "abcd")
		if got := realGUIUpdate(t, gui.g, gui.loop, "read translated list item", pane); got != test.rendered {
			t.Fatalf("list rendering = %q, want %q", got, test.rendered)
		}
		input = chapterModalEsc + "t"
	}
	gui.send(t, strings.Repeat(chapterModalRight, 4), "pan to the end of the overlong list word")
	wait("overlong list item remains readable", func() bool {
		row := sampleRealGUIRow(gui.g, translation.TranslationPane, 1)
		return strings.HasSuffix(realGUICellsText(row.cells), "qr")
	})
}

func TestTranslationFooterInEastAsianWidthMode(t *testing.T) {
	if os.Getenv(translationRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 18, 8, []string{translationRealGUIEnv + "=1", "RUNEWIDTH_EASTASIAN=1"}, true)
		return
	}
	if ui.PaneTextWidth("←") != 2 {
		t.Fatal("expected ambiguous arrows to use two cells")
	}
	gui, _, requests := startControlledTranslation(t)
	gui.send(t, "v\x1b[1;2Ct", "translate in an East Asian width terminal")
	attempt := nextTranslationAttempt(t, requests, "a")
	attempt.reply <- translationReply{result: translation.Result{
		Text:   "First\nabcdefghijklmnopqr\nThird\nFourth\nFifth\nSixth\nLast",
		Source: "en", Target: "ru",
	}}
	waitRealGUI(t, gui.g, gui.loop, "translation result is ready", func() bool {
		return strings.Contains(realGUIFrameText(gui.g, translation.TranslationPane), "Last")
	})
	got := realGUIUpdate(t, gui.g, gui.loop, "read width-safe footer", func() string {
		row := sampleRealGUIRow(gui.g, translation.TranslationPane+"-frame", 7)
		var footer strings.Builder
		for _, cell := range row.cells {
			footer.WriteRune(cell.ch)
		}
		return footer.String()
	})
	if want := "╰ Esc ^v Pg^v <>v╯"; got != want {
		t.Fatalf("footer = %q, want %q", got, want)
	}
}

func TestTranslationFittingWordsWithProviderSpaces(t *testing.T) {
	if os.Getenv(translationRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 20, 12, []string{translationRealGUIEnv + "=1"}, true)
		return
	}
	gui, _, requests := startControlledTranslation(t)
	gui.send(t, "v\x1b[1;2Ct", "translate a passage with padded provider lines")
	attempt := nextTranslationAttempt(t, requests, "a")
	word := "abcdefghijklmnop"
	joined := "abcdefgh\u00a0ijklmno"
	attempt.reply <- translationReply{result: translation.Result{
		Text:   strings.Join([]string{"    " + word, word + "    ", strings.Repeat(" ", 20), "pre " + joined, "   short   "}, "\n"),
		Source: "en", Target: "ru",
	}}
	waitRealGUI(t, gui.g, gui.loop, "translation result is ready", func() bool {
		return strings.Contains(realGUIFrameText(gui.g, translation.TranslationPane), "short")
	})
	check := func() {
		want := strings.Join([]string{word, word, strings.Repeat(" ", 16), "  pre", joined, "     short   "}, "\n")
		got := realGUIUpdate(t, gui.g, gui.loop, "read fitting lines", func() string {
			return realGUIFrameText(gui.g, translation.TranslationPane)
		})
		if got != want {
			t.Fatalf("translation lines = %q, want %q", got, want)
		}
	}
	check()
	gui.send(t, chapterModalRight, "attempt to pan right on fitting content")
	if hints := realGUIUpdate(t, gui.g, gui.loop, "verify panning is unnecessary", func() bool {
		view, err := gui.g.View(translation.TranslationPane)
		if err != nil {
			return false
		}
		left, _ := view.Origin()
		return left == 0 && !strings.Contains(realGUIFrameText(gui.g, translation.TranslationPane+"-frame"), "←→")
	}); !hints {
		t.Fatal("horizontal panning was available for fitting words")
	}
}

func TestTranslationViewportAtMinimumSize(t *testing.T) {
	if os.Getenv(translationRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 18, 8, []string{translationRealGUIEnv + "=1"}, true)
		return
	}
	gui, r, requests := startControlledTranslation(t)
	wait := func(label string, ready func() bool) { waitRealGUI(t, gui.g, gui.loop, label, ready) }
	frame := func() string { return realGUIFrameText(gui.g, translation.TranslationPane+"-frame") }
	row := func(number int) string {
		sample := sampleRealGUIRow(gui.g, translation.TranslationPane, number)
		return realGUICellsText(sample.cells)
	}
	resize := func(width, height uint16) {
		t.Helper()
		if err := unix.IoctlSetWinsize(int(os.Stdin.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Col: width, Row: height}); err != nil {
			t.Fatalf("resize terminal: %v", err)
		}
	}
	gui.send(t, "v\x1b[1;2Ct", "open Translation from the reader")
	attempt := nextTranslationAttempt(t, requests, "a")
	attempt.reply <- translationReply{result: translation.Result{
		Text:   "First\n" + strings.Repeat("界", 11) + "END\nThird\nFourth\nFifth\nSixth\nLast",
		Source: "en", Target: "ru",
	}}
	wait("first translation row is painted", func() bool { return strings.Contains(row(0), "First") })
	gui.send(t, chapterModalDown+chapterModalUp, "scroll by one row in both directions before resize")
	wait("Arrow scrolling preserves the selected book text", func() bool {
		return translationOrigin(gui.g) == 0 && r.CurrentPage == 1 && r.Selection().Text == "a"
	})
	frameRow := func(number int) []realGUICell {
		return sampleRealGUIRow(gui.g, translation.TranslationPane+"-frame", number).cells
	}
	checkScrollbar := func(want string) bool {
		var rightBorder strings.Builder
		for number := 1; number < 7; number++ {
			cells := frameRow(number)
			if len(cells) != 18 {
				return false
			}
			rightBorder.WriteRune(cells[17].ch)
		}
		return rightBorder.String() == want
	}
	wait("the scrollbar starts at the top and the text has padding on every edge", func() bool {
		top, bottom := frameRow(1), frameRow(6)
		wide := frameRow(3)
		blank := "│" + strings.Repeat(" ", 16) + "│"
		return strings.HasSuffix(frame(), "↓╯") && checkScrollbar("│▓▓░░│") && translationOrigin(gui.g) == 0 &&
			realGUICellsText(top) == blank && realGUICellsText(bottom) == blank &&
			wide[1].ch == ' ' && wide[2].ch == '界' && wide[16].ch == ' '
	})
	gui.send(t, chapterModalPgDn, "move the scrollbar to the bottom")
	wait("the thumb reaches the bottom beside the final row", func() bool {
		return strings.HasSuffix(frame(), "↑╯") && checkScrollbar("│░░▓▓│") && strings.Contains(row(3), "Last")
	})
	gui.send(t, chapterModalPgUp, "return to the top before resizing")
	wait("the thumb returns to the top", func() bool { return checkScrollbar("│▓▓░░│") })
	resize(18, 5)
	wait("compact frame shows vertical and page keys over the first row", func() bool {
		return r.Height == 5 && !r.Selecting() && strings.Contains(frame(), "Esc ↑↓ Pg↑↓") && !strings.Contains(frame(), "←→")
	})
	gui.send(t, chapterModalDown, "bring the overlong row into the one-row viewport")
	wait("Down exposes the long word and horizontal keys", func() bool {
		return translationOrigin(gui.g) == 1 && strings.Contains(frame(), "←→") && strings.HasSuffix(frame(), "↑↓╯")
	})
	gui.send(t, chapterModalRight, "pan one cell over the edge of a wide glyph")
	wait("wide glyphs are clipped before they can overwrite the frame", func() bool {
		return row(0) == " "+strings.Repeat("界", 6)+" "
	})
	gui.send(t, strings.Repeat(chapterModalRight, 20), "pan through the overlong word")
	wait("the end of the overlong word is visible", func() bool {
		return strings.HasSuffix(row(0), "END") && translationOrigin(gui.g) == 1
	})
	gui.send(t, strings.Repeat(chapterModalLeft, 20), "pan back to the start of the overlong word")
	wait("the overlong word returns to the left edge", func() bool { return row(0) == strings.Repeat("界", 7) })
	gui.send(t, chapterModalPgDn, "move down one viewport")
	wait("Page Down advances by one row in the minimum viewport", func() bool {
		return translationOrigin(gui.g) == 2 && strings.Contains(row(0), "Third") && !strings.Contains(frame(), "←→")
	})
	gui.send(t, strings.Repeat(chapterModalDown, 5), "reach the final row")
	wait("Down stops at the final row", func() bool {
		return translationOrigin(gui.g) == 6 && strings.Contains(row(0), "Last")
	})
	gui.send(t, chapterModalUp, "move up one row")
	wait("Up lands on the preceding row", func() bool { return translationOrigin(gui.g) == 5 })
	gui.send(t, strings.Repeat(chapterModalPgUp, 6), "page back to the top")
	wait("Page Up reaches the first row and stays there", func() bool { return translationOrigin(gui.g) == 0 })
	gui.send(t, strings.Repeat(chapterModalPgDn, 6), "return to the lower bound before enlarging the viewport")
	wait("translation is at the lower bound", func() bool { return translationOrigin(gui.g) == 6 })
	resize(32, 12)
	wait("resize clamps the origin and hides the scrollbar when the result fits", func() bool {
		return r.Width == 32 && translationOrigin(gui.g) == 0 && strings.Contains(row(1), "END") &&
			strings.Contains(row(6), "Last") && !strings.ContainsAny(frame(), "▓░") &&
			!strings.Contains(frame(), "←→") && r.CurrentPage == 1
	})
}

type translationReply struct {
	result translation.Result
	err    error
}

type translationAttempt struct {
	text  string
	ctx   context.Context
	reply chan translationReply
}

func startControlledTranslation(t *testing.T) (*chapterModalGUI, *AppPresenter, <-chan translationAttempt) {
	t.Helper()
	rows := make([]SourceLine, 100)
	for i := range rows {
		rows[i].Text = "abcd"
	}
	r, _ := chapterModalReaderFromRows(t, rows, 0)
	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	t.Cleanup(r.Close)
	requests := make(chan translationAttempt, 8)
	r.translate = func(ctx context.Context, text string) (translation.Result, error) {
		attempt := translationAttempt{text: text, ctx: ctx, reply: make(chan translationReply, 1)}
		requests <- attempt
		select {
		case reply := <-attempt.reply:
			return reply.result, reply.err
		case <-done:
			return translation.Result{}, context.Canceled
		}
	}
	return startChapterModalGUI(t, r), r, requests
}

func nextTranslationAttempt(t *testing.T, requests <-chan translationAttempt, want string) translationAttempt {
	t.Helper()
	select {
	case attempt := <-requests:
		if attempt.text != want {
			t.Fatalf("translation attempt = %q, want %q", attempt.text, want)
		}
		return attempt
	case <-time.After(5 * time.Second):
		t.Fatal("translation did not start")
		return translationAttempt{}
	}
}

func checkNoTranslationAttempt(t *testing.T, requests <-chan translationAttempt) {
	t.Helper()
	select {
	case attempt := <-requests:
		t.Fatalf("unexpected translation attempt for %q", attempt.text)
	default:
	}
}

func checkTranslationCancelled(t *testing.T, attempt translationAttempt) {
	t.Helper()
	select {
	case <-attempt.ctx.Done():
		if !errors.Is(attempt.ctx.Err(), context.Canceled) {
			t.Fatalf("request context = %v, want cancelled", attempt.ctx.Err())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("translation was not cancelled")
	}
}

func checkTranslationAnimation(t *testing.T, gui *chapterModalGUI) {
	t.Helper()
	pane := func() string { return realGUIFrameText(gui.g, translation.TranslationPane) }
	var first string
	waitRealGUI(t, gui.g, gui.loop, "first pending frame", func() bool {
		first = pane()
		return strings.Contains(first, "Translating…")
	})
	waitRealGUI(t, gui.g, gui.loop, "spinner frame advances without key input", func() bool {
		frame := pane()
		return frame != first && strings.Contains(frame, "Translating…")
	})
}

func translationOrigin(g *gocui.Gui) int {
	view, err := g.View(translation.TranslationPane)
	if err != nil {
		return -1
	}
	_, top := view.Origin()
	return top
}

func TestTranslationPreservesSelectionDuringNarration(t *testing.T) {
	if os.Getenv(translationRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 80, 24, []string{translationRealGUIEnv + "=1"}, true)
		return
	}
	rows := make([]SourceLine, 100)
	for i := range rows {
		rows[i].Text = "abcd"
	}
	r, saves := chapterModalReaderFromRows(t, rows, 0)
	t.Cleanup(r.Close)
	spans := make(chan tts.Span, 2)
	r.narration.Play = func(ctx context.Context, _ *piper.Playback, _ string, _ int, _ func() (tts.Sentence, bool),
		ready func(), highlight func(tts.Source), _ piper.DownloadUI) error {
		ready()
		for {
			select {
			case span := <-spans:
				highlight(tts.Source{Span: span})
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	r.translate = func(context.Context, string) (translation.Result, error) {
		return translation.Result{Text: "Result", Source: "en", Target: "ru"}, nil
	}
	gui := startChapterModalGUI(t, r)
	wait := func(label string, ready func() bool) { waitRealGUI(t, gui.g, gui.loop, label, ready) }
	gui.send(t, "s", "start narration")
	wait("narration plays on the first spread", func() bool {
		return r.CurrentPage == 1 && r.TotalPages >= 3 && r.Narration().Playing
	})
	gui.send(t, "v\x1b[1;2Ct", "translate while narration plays")
	wait("translation takes focus", func() bool { return chapterCurrentViewName(gui.g) == translation.TranslationPane })

	start := realGUIUpdate(t, gui.g, gui.loop, "find the first off-screen page", func() int { return r.PagePosition(3).Offset })
	spokenOffscreen := tts.Span{Start: start, End: start + 1}
	spans <- spokenOffscreen
	wait("narration keeps playing past the selected page", func() bool {
		state := r.Narration()
		return state.Playing && !state.Paused && state.Highlight == spokenOffscreen
	})
	gui.send(t, chapterModalEsc, "return to the anchored page and selection")
	wait("Esc restores the highlighted selection without saving a page turn", func() bool {
		return r.CurrentPage == 1 && r.Selection().Text == "a" && textSelectionCaretAt(gui.g, "left", 1, 0) &&
			strings.HasPrefix(textSelectionReverseCells(gui.g, "left", 0, 0), "a") && len(saves.snapshot()) == 0
	})
	spans <- tts.Span{Start: start + 1, End: start + 2}
	wait("narration follows the next phrase after Translation closes", func() bool {
		return r.CurrentPage == 3 && !r.Selecting() && r.Narration().Playing && len(saves.snapshot()) == 1
	})
}

func TestTranslationNarrowTerminalGuidance(t *testing.T) {
	if os.Getenv(translationRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 17, 24, []string{translationRealGUIEnv + "=1"}, true)
		return
	}
	r, _ := chapterModalReaderFromRows(t, []SourceLine{{Text: "a b"}}, 0)
	calls := make(chan string, 2)
	r.translate = func(_ context.Context, text string) (translation.Result, error) {
		calls <- text
		return translation.Result{Text: "Result", Source: "en", Target: "ru"}, nil
	}
	gui := startChapterModalGUI(t, r)
	wait := func(label string, ready func() bool) { waitRealGUI(t, gui.g, gui.loop, label, ready) }
	guidance := func() bool { return strings.Contains(realGUIFrameText(gui.g, "book-status"), "Widen terminal") }

	gui.send(t, "v"+chapterModalRight+"\x1b[1;2Ct", "translate a selected space in a narrow terminal")
	wait("blank selection keeps its caret without guidance", func() bool {
		return r.Selection().Text == " " && gui.g.Cursor && !guidance()
	})
	checkNoTranslationRequest(t, calls)

	gui.send(t, chapterModalEsc+"v\x1b[1;2Ct", "translate a non-blank selection in a narrow terminal")
	wait("widening guidance appears while the original selection and caret stay active", func() bool {
		return r.Selection().Text == "a" && textSelectionCaretAt(gui.g, "left", 1, 0) && guidance() &&
			!chapterViewPresent(gui.g, translation.TranslationPane)
	})
	checkNoTranslationRequest(t, calls)
}

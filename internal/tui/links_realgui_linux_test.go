//go:build linux

package tui

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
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
)

func TestLinkPreviewRealGUI(t *testing.T) {
	if os.Getenv(chapterModalRealGUIEnv) != "1" {
		var output bytes.Buffer
		runRealGUITest(t, t.Name(), 80, 24, []string{chapterModalRealGUIEnv + "=1"}, true, &output)
		for _, text := range []string{"1/2", fordNote, "shallow river"} {
			if !strings.Contains(output.String(), text) {
				t.Errorf("terminal output missing %q", text)
			}
		}
		return
	}
	highlights := make(chan func(tts.Source), 1)
	play := func(ctx context.Context, _ *piper.Playback, _ string, _ int,
		_ func() (tts.Sentence, bool), ready func(), highlight func(tts.Source), _ piper.DownloadUI) error {
		ready()
		select {
		case highlights <- highlight:
		case <-ctx.Done():
			return ctx.Err()
		}
		<-ctx.Done()
		return ctx.Err()
	}
	p, journal := openLinkBook(t, play)
	gui := startChapterModalGUI(t, p)
	wait := func(label string, check func() bool) {
		t.Helper()
		waitRealGUI(t, gui.g, gui.loop, label, check)
	}
	reader := func() bool { return chapterCurrentViewName(gui.g) == "status" && !p.LinkState().Open }
	wait("reader with both references", func() bool {
		return reader() && strings.Contains(realGUIFrameText(gui.g, "left"), "The ford[1] and the bridge[2].")
	})
	before := realGUIUpdate(t, gui.g, gui.loop, "initial pagination", p.Reading)
	offscreen := realGUIUpdate(t, gui.g, gui.loop, "locate late highlight", func() int {
		return p.PageAtPosition(history.Position{Offset: 450})
	})
	if offscreen <= before.Visible {
		t.Fatalf("late highlight on visible page %d", offscreen)
	}
	saved := linkJournal(t, journal)
	start := func() func(tts.Source) {
		t.Helper()
		gui.send(t, "s", "start narration")
		select {
		case callback := <-highlights:
			wait("playing", func() bool { return reader() && p.Narration().Playing })
			return callback
		case <-time.After(5 * time.Second):
			t.Fatal("narration did not start")
			return nil
		}
	}
	phrase := func(offset int, playing, paused bool) {
		t.Helper()
		wait("active narration and reader focus", func() bool {
			state := p.Narration()
			return reader() && state.Active && state.Playing == playing && state.Paused == paused &&
				state.Highlight.Start == offset && state.Highlight.End > offset
		})
	}
	first := start()
	first(tts.Source{Span: tts.Span{Start: 0, End: 13}})
	phrase(0, true, false)
	gui.send(t, chapterModalEnter, "ignore Enter while playing")
	phrase(0, true, false)
	gui.send(t, chapterModalTab+chapterModalEnter, "next phrase and ignore Enter during selection")
	phrase(14, false, false)
	gui.send(t, chapterModalBacktab+chapterModalEnter, "previous phrase")
	phrase(0, false, false)
	gui.send(t, "s", "stop selecting a phrase")
	second := start()
	second(tts.Source{Span: tts.Span{Start: 14, End: 28}})
	phrase(14, true, false)
	gui.send(t, " "+chapterModalEnter, "pause and ignore Enter")
	phrase(14, true, true)
	gui.send(t, chapterModalBacktab+chapterModalEnter, "previous phrase while paused")
	phrase(0, false, false)
	gui.send(t, chapterModalTab+chapterModalEnter, "next phrase")
	phrase(14, false, false)
	gui.send(t, "s", "stop phrase selection")
	late := start()
	late(tts.Source{Span: tts.Span{Start: 0, End: 13}})
	phrase(0, true, false)

	preview := func(title, text string) {
		t.Helper()
		wait(title, func() bool {
			focus := chapterCurrentViewName(gui.g)
			return focus != "status" && p.LinkState().Open && !p.Narration().Active &&
				strings.Contains(realGUIFrameText(gui.g, focus+"-frame"), title) &&
				strings.TrimSpace(realGUIFrameText(gui.g, focus)) == text
		})
	}
	gui.send(t, "s"+chapterModalTab, "stop and open first link in one batch")
	preview("1/2", fordNote)
	late(tts.Source{Span: tts.Span{Start: 450, End: 458}})
	realGUIUpdate(t, gui.g, gui.loop, "deliver stale highlight", func() bool {
		p.ApplyPending()
		return true
	})
	preview("1/2", fordNote)
	for _, key := range []string{chapterModalRight, chapterModalLeft, chapterModalDown, chapterModalUp, "q", chapterModalEsc} {
		gui.send(t, key, "close without moving")
		wait("reader restored", func() bool { return reader() && p.Reading() == before })
		gui.send(t, chapterModalBacktab, "resume in reverse")
		preview("2/2", "The other bank.")
		gui.send(t, chapterModalTab, "wrap forward")
		preview("1/2", fordNote)
	}
	for _, step := range []struct{ key, title, text string }{
		{chapterModalBacktab, "2/2", "The other bank."},
		{chapterModalTab, "1/2", fordNote},
		{chapterModalTab, "2/2", "The other bank."},
		{chapterModalBacktab, "1/2", fordNote},
	} {
		gui.send(t, step.key, step.title)
		preview(step.title, step.text)
	}
	focus := realGUIUpdate(t, gui.g, gui.loop, "link focus", func() string { return chapterCurrentViewName(gui.g) })
	resizeChapterModalTerminal(t, gui, 20, 7, "link no longer visible", "status")
	resizeChapterModalTerminal(t, gui, 80, 24, "restore spread", "status")
	gui.send(t, chapterModalTab, "first link after reflow")
	preview("1/2", fordNote)
	gui.send(t, chapterModalEsc, "cancel")
	wait("reader restored without moving", func() bool {
		return reader() && p.Reading() == before && !chapterViewPresent(gui.g, focus)
	})
	if !bytes.Equal(saved, linkJournal(t, journal)) {
		t.Fatal("preview changed journal")
	}
	gui.send(t, chapterModalEnter+chapterModalTab, "inert Enter then resume")
	preview("2/2", "The other bank.")
	gui.send(t, chapterModalEsc+chapterModalRight, "cancel and turn page")
	wait("reader handled queued arrow", func() bool { return reader() && p.Reading().CurrentPage == 3 })
}

func TestLinkTooltipRealGUI(t *testing.T) {
	if os.Getenv(chapterModalRealGUIEnv) != "1" {
		for _, mode := range []string{"0", "1"} {
			runRealGUITest(t, t.Name(), 80, 24, []string{chapterModalRealGUIEnv + "=1", "RUNEWIDTH_EASTASIAN=" + mode}, true)
		}
		return
	}
	root := t.TempDir()
	t.Setenv("XDG_STATE_HOME", root)
	path := filepath.Join(root, "notes.fb2")
	const notes = `<FictionBook xmlns:l="http://www.w3.org/1999/xlink">
<description><title-info><book-title>Two notes</book-title><lang>en</lang></title-info></description>
<body><section id="story"><title><p>The crossing</p></title>
<p>We crossed at dawn <a type="note" l:href="#ford">[1]</a> and saw the tower <a l:href="#tower">[2]</a>.</p>
<p>Passage 1. The track followed the river upstream.</p>
</section></body><body name="notes">
<section id="ford"><p>A ford is a shallow river crossing.</p></section>
<section id="tower"><p>A tower.</p></section></body></FictionBook>`
	if err := os.WriteFile(path, []byte(notes), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := NewAppPresenter(StartupOptions{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	gui := startChapterModalGUI(t, p)
	waitRealGUI(t, gui.g, gui.loop, "opening page", func() bool {
		return chapterCurrentViewName(gui.g) == "status" && strings.Contains(realGUIFrameText(gui.g, "left"), "[1]")
	})
	check := func(w, x, y int, want ...string) {
		t.Helper()
		cells := paintedCells(t, gui)
		for i, line := range want {
			if ui.PaneTextWidth("╭") > 1 {
				line = strings.NewReplacer("╭", "+", "╮", "+", "╰", "+", "╯", "+", "─", "-", "│", "|").Replace(line)
			}
			var row strings.Builder
			for _, cell := range cells[(y+i)*w+x:][:len([]rune(line))] {
				row.WriteRune(cell.Ch)
			}
			if got := row.String(); got != line {
				t.Fatalf("row %d = %q, want %q", i, got, line)
			}
		}
	}
	before := paintedCells(t, gui)
	if got := before[7*80+23]; got.Ch != '[' || got.Fg&termbox.AttrUnderline == 0 {
		t.Fatalf("first reference = %+v", got)
	}
	gui.send(t, chapterModalTab, "select ford")
	check(80, 23, 8, "╭ 1/2 ────────────────────────────────╮", "│ A ford is a shallow river crossing. │", "╰─────────────────────────────────────╯")
	after := paintedCells(t, gui)
	for i := 23; i < 26; i++ {
		cell := after[7*80+i]
		if cell.Bg == before[7*80+i].Bg || cell.Fg&termbox.AttrUnderline == 0 {
			t.Errorf("highlight at %d = %+v", i, cell)
		}
	}
	if after[7*80+22] != before[7*80+22] || after[7*80+26] != before[7*80+26] || after[8*80+8] != before[8*80+8] {
		t.Fatal("unselected text or second reference changed")
	}
	gui.send(t, chapterModalEsc, "restore page")
	if !slices.Equal(before, paintedCells(t, gui)) {
		t.Fatal("reading page failed to restore")
	}
	realGUIUpdate(t, gui.g, gui.loop, "small book", func() bool {
		p.SetBook(&book.Book{Contents: []book.Block{
			{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "[1]", Link: "#ford"}}},
			{ID: "ford", Inlines: []book.Inline{{Text: fordNote}}},
		}}, history.Position{})
		return true
	})
	resizeChapterModalTerminal(t, gui, 20, 7, "minimum reader", "status")
	small := paintedCells(t, gui)
	if got := small[2*20+4]; got.Ch != '[' {
		t.Fatalf("small reference = %+v", got)
	}
	gui.send(t, chapterModalTab, "small preview")
	ellipsis := "…"
	if ui.PaneTextWidth(ellipsis) > 1 {
		ellipsis = "..."
	}
	check(20, 0, 3, "╭ 1/1 ─────────────╮", "│ A ford is a      │", "│ shallow river"+ellipsis+strings.Repeat(" ", 4-len([]rune(ellipsis)))+"│", "╰──────────────────╯")
	gui.send(t, "q", "close tooltip")
	if !slices.Equal(small, paintedCells(t, gui)) {
		t.Fatal("status failed to restore")
	}
}

func TestLinkAccentRealGUI(t *testing.T) {
	runChapterModalCases(t, "^TestLinkAccentRealGUI$", func(t *testing.T) {
		p := openInlineEPUB(t, `<p>Café <a href="#place">[1]</a> B.</p><p>Á̸ <a href="#place">é</a> C.</p><p id="place">Note.</p>`)
		gui := startChapterModalGUI(t, p)
		waitRealGUI(t, gui.g, gui.loop, "opening page", func() bool {
			return chapterCurrentViewName(gui.g) == "status" && strings.Contains(realGUIFrameText(gui.g, "left"), "[1]")
		})
		before := paintedCells(t, gui)
		check := func(y, x int, want string, selected string) {
			t.Helper()
			cells := paintedCells(t, gui)
			prefix, _, _ := strings.Cut(want, selected)
			start := ui.PaneTextWidth(prefix)
			for i, ch := range []rune(ui.PaneCells(want)) {
				cell := cells[y*80+x+i]
				if cell.Ch != ch {
					t.Fatalf("row %d col %d = %q, want %q", y+1, x+i+1, cell.Ch, ch)
				}
				if i >= start && i < start+ui.PaneTextWidth(selected) && cell.Bg == before[y*80+x+i].Bg {
					t.Fatalf("not highlighted at col %d", x+i+1)
				}
			}
		}
		gui.send(t, chapterModalTab, "select after decomposed accent")
		corner := '╭'
		if ui.PaneTextWidth("╭") > 1 {
			corner = '+'
		}
		check(2, 4, "Café [1] B.", "[1]")
		if got := paintedCells(t, gui)[3*80+4+ui.PaneTextWidth("Café ")].Ch; got != corner {
			t.Fatalf("first anchor = %q", got)
		}
		gui.send(t, chapterModalTab, "select decomposed label")
		check(2, 4, "Café [1] B.", "")
		check(4, 4, "Á<U+0338> é C.", "é")
		if got := paintedCells(t, gui)[5*80+4+ui.PaneTextWidth("Á<U+0338> ")].Ch; got != corner {
			t.Fatalf("second anchor = %q", got)
		}
		gui.send(t, "q", "restore reader")
		if !slices.Equal(before, paintedCells(t, gui)) {
			t.Fatal("reader changed after closing")
		}
		gui.send(t, "v}", "select original text")
		waitRealGUI(t, gui.g, gui.loop, "source unchanged", func() bool { return p.Selection().Text == "Cafe\u0301 [1] B." })
	})
}

func TestLinkStyledAccentRealGUI(t *testing.T) {
	runChapterModalCases(t, "^TestLinkStyledAccentRealGUI$", func(t *testing.T) {
		p := openInlineEPUB(t, `<p>Caf<em>e</em>́ <a href="#place">[1]</a> B.</p><p>e<a href="#place">́</a> next.</p><p id="place">Note.</p>`)
		gui := startChapterModalGUI(t, p)
		waitRealGUI(t, gui.g, gui.loop, "opening page", func() bool {
			return chapterCurrentViewName(gui.g) == "status" && strings.Contains(realGUIFrameText(gui.g, "left"), "[1]")
		})
		original := paintedCells(t, gui)
		gui.send(t, chapterModalTab, "select after inline style")
		cells := paintedCells(t, gui)
		corner := '╭'
		if ui.PaneTextWidth("╭") > 1 {
			corner = '+'
		}
		first := 2*80 + 4 + ui.PaneTextWidth("Café ")
		if cells[2*80+7].Ch != 'é' || cells[2*80+7].Fg&termbox.AttrCursive == 0 || cells[first].Ch != '[' || cells[first].Bg == original[first].Bg || cells[first+80].Ch != corner {
			t.Fatalf("styled row %q, anchor %q", cells[2*80+4:2*80+22], cells[first+80].Ch)
		}
		gui.send(t, chapterModalTab, "select combining mark")
		cells = paintedCells(t, gui)
		if cells[4*80+4].Ch != 'é' || cells[4*80+4].Fg&termbox.AttrUnderline == 0 || cells[4*80+4].Bg == original[4*80+4].Bg || cells[5*80+4].Ch != corner {
			t.Fatal("the link did not cover its complete grapheme")
		}
		gui.send(t, "q", "restore reader")
		if !slices.Equal(original, paintedCells(t, gui)) {
			t.Fatal("reader changed after closing")
		}
		gui.send(t, "v}", "select original text")
		waitRealGUI(t, gui.g, gui.loop, "source unchanged", func() bool { return p.Selection().Text == "Cafe\u0301 [1] B." })
		gui.send(t, chapterModalEsc, "end selection")
		resizeChapterModalTerminal(t, gui, 24, 7, "narrow spread", "status")
		gui.send(t, chapterModalTab, "select first link in narrow spread")
		cells = paintedCells(t, gui)
		if cells[2*24+7].Ch != 'é' || cells[2*24+14].Ch != '[' || cells[3*24+14].Ch != corner {
			t.Fatalf("narrow spread lost the accent or anchor: %q", cells[2*24:4*24])
		}
	})
}

func TestLinkUnderlyingAccentRealGUI(t *testing.T) {
	runChapterModalCases(t, "^TestLinkUnderlyingAccentRealGUI$", func(t *testing.T) {
		p := openInlineEPUB(t, `<p>At dawn we see <a href="#place">[1]</a> B.</p><p id="place">Café should remain unchanged.</p>`)
		gui := startChapterModalGUI(t, p)
		waitRealGUI(t, gui.g, gui.loop, "opening page", func() bool {
			return chapterCurrentViewName(gui.g) == "status" && strings.Contains(realGUIFrameText(gui.g, "left"), "[1]")
		})
		journal := filepath.Join(os.Getenv("XDG_STATE_HOME"), "ader", "history.jsonl")
		before, saved := paintedCells(t, gui), linkJournal(t, journal)
		gui.send(t, chapterModalTab+chapterModalBacktab, "cycle single occurrence")
		gui.send(t, "q", "restore note")
		after := paintedCells(t, gui)
		if !slices.Equal(before, after) || !bytes.Equal(saved, linkJournal(t, journal)) {
			t.Fatal("reader or journal changed after dismissal")
		}
		var row strings.Builder
		for _, cell := range after[4*80+4 : 4*80+39] {
			row.WriteRune(cell.Ch)
		}
		if got := strings.TrimRight(row.String(), " "); got != ui.PaneCells("Café should remain unchanged.") {
			t.Fatalf("restored note = %q", got)
		}
		gui.send(t, "v"+chapterModalDown+"}", "select unlinked note")
		waitRealGUI(t, gui.g, gui.loop, "copy source", func() bool { return p.Selection().Text == "Cafe\u0301 should remain unchanged." })
	})
}

func TestLinkWideEdgeRealGUI(t *testing.T) {
	runChapterModalCases(t, "^TestLinkWideEdgeRealGUI$", func(t *testing.T) {
		p := openInlineEPUB(t, `<p>A <a href="#place">[1]</a> B.</p><p id="place">a界 a界 a界 a界 a界</p>`)
		gui := startChapterModalGUI(t, p)
		waitRealGUI(t, gui.g, gui.loop, "opening page", func() bool {
			return chapterCurrentViewName(gui.g) == "status" && strings.Contains(realGUIFrameText(gui.g, "left"), "a界")
		})
		before := paintedCells(t, gui)
		const edge = 4*80 + 6
		if before[edge-1].Ch != '界' || before[edge].Ch != ' ' {
			t.Fatalf("wide glyph before frame = %q %q", before[edge-1].Ch, before[edge].Ch)
		}
		gui.send(t, chapterModalTab, "show frame over wide glyph")
		cells := paintedCells(t, gui)
		left, top, bottom := '│', '╭', '╰'
		if ui.PaneTextWidth("╭") > 1 {
			left, top, bottom = '|', '+', '+'
		}
		if cells[edge-1].Ch != ' ' || cells[edge].Ch != left {
			t.Fatalf("left edge = %q %q, want blank then border", cells[edge-1].Ch, cells[edge].Ch)
		}
		if cells[edge-2] != before[edge-2] || cells[edge-80].Ch != top || cells[edge+80].Ch != bottom {
			t.Fatal("adjacent text or frame corners changed")
		}
		gui.send(t, "q", "restore reader")
		if !slices.Equal(before, paintedCells(t, gui)) {
			t.Fatal("reader changed after closing")
		}
	})
}

func TestLinkCompactExcerptRealGUI(t *testing.T) {
	runChapterModalCases(t, "^TestLinkCompactExcerptRealGUI$", func(t *testing.T) {
		root := t.TempDir()
		t.Setenv("XDG_STATE_HOME", root)
		path := filepath.Join(root, "compact.fb2")
		const source = `<FictionBook xmlns:l="http://www.w3.org/1999/xlink"><body><section>
<p>A <a l:href="#place">[1]</a> B.</p></section></body><body name="notes">
<section id="place"><p>A</p><p>B</p><p>C</p><p>D</p></section></body></FictionBook>`
		if err := os.WriteFile(path, []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
		p, err := NewAppPresenter(StartupOptions{Path: path})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		gui := startChapterModalGUI(t, p)
		waitRealGUI(t, gui.g, gui.loop, "opening page", func() bool {
			return chapterCurrentViewName(gui.g) == "status" && strings.Contains(realGUIFrameText(gui.g, "left"), "[1]")
		})
		gui.send(t, chapterModalTab, "overflowing paragraphs")
		want := []string{"╭ 1/1 ╮", "│ A   │", "│ B   │", "│ C…  │", "╰─────╯"}
		if ui.PaneTextWidth("…") > 1 {
			want = []string{"+ 1/1 -+", "| A    |", "| B    |", "| C... |", "+------+"}
		}
		cells := paintedCells(t, gui)
		var got []string
		for i, line := range want {
			var row strings.Builder
			for _, cell := range cells[(3+i)*80+6:][:len([]rune(line))] {
				row.WriteRune(cell.Ch)
			}
			got = append(got, row.String())
		}
		if !slices.Equal(got, want) {
			t.Fatalf("frame = %q, want %q", got, want)
		}
	})
}

func TestLinkOverwideGraphemeRealGUI(t *testing.T) {
	runChapterModalCases(t, "^TestLinkOverwideGraphemeRealGUI$", func(t *testing.T) {
		p := openInlineEPUB(t, `<p><a href="#n">[1]</a></p><p id="n">`+strings.Repeat("\u1100", 10)+`</p>`)
		gui := startChapterModalGUI(t, p)
		waitRealGUI(t, gui.g, gui.loop, "opening page", func() bool {
			return chapterCurrentViewName(gui.g) == "status" && strings.Contains(realGUIFrameText(gui.g, "left"), "[1]")
		})
		resizeChapterModalTerminal(t, gui, 20, 7, "minimum reader", "status")
		before := paintedCells(t, gui)
		gui.send(t, chapterModalTab, "one overwide grapheme")
		cells := paintedCells(t, gui)
		if got := cells[4*20+6].Ch; got != '…' && got != '.' {
			t.Fatalf("overflow marker = %q", got)
		}
		gui.send(t, "q", "restore reader")
		if !slices.Equal(before, paintedCells(t, gui)) {
			t.Fatal("reader changed after closing")
		}
	})
}

func TestLinkTallRealGUI(t *testing.T) {
	runChapterModalCases(t, "^TestLinkTallRealGUI$", func(t *testing.T) {
		p := openInlineEPUB(t, `<p><a href="#n">abcdefghijklmnopqrstuvwx</a></p><p id="n">A tall link needs some space beside the page. A longer note occupies at least three rows of this tooltip.</p>`)
		gui := startChapterModalGUI(t, p)
		waitRealGUI(t, gui.g, gui.loop, "opening page", func() bool {
			return chapterCurrentViewName(gui.g) == "status" && strings.Contains(realGUIFrameText(gui.g, "left"), "abcdefghijklmn")
		})
		resizeChapterModalTerminal(t, gui, 40, 9, "two rows", "status")
		before := paintedCells(t, gui)
		gui.send(t, chapterModalTab, "select two-row link")
		after := paintedCells(t, gui)
		var count int
		for i, cell := range before {
			if cell.Fg&termbox.AttrUnderline == 0 {
				continue
			}
			count++
			if got := after[i]; got.Bg == cell.Bg || got.Ch != cell.Ch {
				t.Fatalf("wrapped cell %d = %+v, want highlighted %q", i, got, cell.Ch)
			}
		}
		if count != 24 || after[4*40+1].Ch != '╭' {
			t.Fatalf("highlighted %d cells, frame below = %q", count, after[4*40+1].Ch)
		}
	})
}

func TestLinkHandoffRealGUI(t *testing.T) {
	runChapterModalCases(t, "^TestLinkHandoffRealGUI$", func(t *testing.T) {
		play := func(ctx context.Context, _ *piper.Playback, _ string, _ int, _ func() (tts.Sentence, bool), ready func(), _ func(tts.Source), _ piper.DownloadUI) error {
			ready()
			<-ctx.Done()
			return ctx.Err()
		}
		p, journal := openCrossing(t, play)
		gui := startChapterModalGUI(t, p)
		check := func(label string, ok func() bool) {
			t.Helper()
			waitRealGUI(t, gui.g, gui.loop, label, ok)
		}
		reader := func() bool { return chapterCurrentViewName(gui.g) == "status" && !p.LinkState().Open }
		check("initial page", reader)
		saved := linkJournal(t, journal)
		gui.send(t, chapterModalEnter+chapterModalBacktab+"zTb[]"+"\x1b[1;2C", "reverse entry and ignored commands")
		check("last link", func() bool { return p.LinkState().Label == "lost" && !p.Selecting() })
		gui.send(t, chapterModalEsc+chapterModalTab, "dismiss and advance")
		check("first link", func() bool { return p.LinkState().Label == "[1]" })
		gui.send(t, "/Walking.", "open search and type")
		check("search focused", func() bool {
			return p.SearchState().Query == "Walking." && p.SearchState().Open && chapterCurrentViewName(gui.g) != "status"
		})
		gui.send(t, chapterModalEnter, "submit")
		check("preview", func() bool { return p.SearchState().Preview })
		gui.send(t, chapterModalEsc+chapterModalTab, "resume after search")
		check("second link after search", func() bool { return p.LinkState().Label == "[2]" })
		gui.send(t, "v\x1b[1;2C"+chapterModalTab+chapterModalBacktab, "select and extend")
		check("selection", func() bool { return p.Selecting() && p.Selection().Text != "" && !p.LinkState().Open })
		gui.send(t, chapterModalEsc, "end selection")
		check("reader", reader)
		for _, step := range []struct {
			key  string
			open func() bool
		}{
			{"?", func() bool { return p.Help() != "" }},
			{"o", func() bool {
				return strings.Contains(realGUIFrameText(gui.g, chapterCurrentViewName(gui.g)), "Chapters")
			}},
			{"c", func() bool { return p.Chapters().Open }},
			{"B", func() bool {
				return strings.Contains(realGUIFrameText(gui.g, chapterCurrentViewName(gui.g)), "No bookmarks")
			}},
			{"r", func() bool { return p.Books().Open }},
			{"f", func() bool { return p.Books().Open }},
			{"L", func() bool { return p.Books().Open }},
			{"t", func() bool { return p.Themes().Open }},
			{"n", func() bool { return p.SearchState().Preview }},
			{"N", func() bool { return p.SearchState().Preview }},
		} {
			gui.send(t, chapterModalTab+step.key, "open "+step.key)
			check(step.key, func() bool { return !p.LinkState().Open && step.open() })
			if step.key == "?" {
				help := realGUIUpdate(t, gui.g, gui.loop, "read shortcut help", func() string { return realGUIFrameText(gui.g, chapterCurrentViewName(gui.g)) })
				for _, want := range []string{"Next / previous link", "Follow selected link", "Close link preview"} {
					if !strings.Contains(help, want) {
						t.Fatalf("missing %q in help %q", want, help)
					}
				}
			}
			gui.send(t, chapterModalEsc, "close "+step.key)
			check("reader after "+step.key, reader)
		}
		gui.send(t, chapterModalTab+"l", "toggle layout")
		check("single page", func() bool { return reader() && p.Reading().Visible == 1 })
		gui.send(t, chapterModalTab+"l", "restore spread")
		check("spread", func() bool { return reader() && p.Reading().Visible == 2 })
		gui.send(t, chapterModalTab+"s", "start speech")
		check("playing", func() bool { return reader() && p.Narration().Playing })
		gui.send(t, "s"+chapterModalTab+" ", "stop and forward space")
		check("stopped", func() bool { return reader() && !p.Narration().Active })
		if !bytes.Equal(saved, linkJournal(t, journal)) {
			t.Fatal("canceling shortcuts changed journal")
		}
		gui.send(t, chapterModalTab+","+chapterModalTab+".", "empty history")
		check("reader after empty history", reader)
		for _, keys := range [][2]string{{"j", "k"}, {chapterModalPgDn, chapterModalPgUp}} {
			gui.send(t, chapterModalTab+keys[0], "turn forward")
			check("page three", func() bool { return reader() && p.Reading().CurrentPage == 3 })
			gui.send(t, keys[1], "turn back")
			check("page one", func() bool { return reader() && p.Reading().CurrentPage == 1 })
		}
		gui.send(t, chapterModalTab+chapterModalEnter+chapterModalTab+",", "jump then back")
		check("origin", func() bool { return reader() && p.Reading().Position == (history.Position{}) })
		gui.send(t, chapterModalTab+".", "forward")
		check("short note", func() bool {
			return reader() && p.Reading().Position.Offset == len("préface.\nOpening\nA [1] and [2] and lost.\n")
		})
	})
}

func TestLinkHistoryRealGUI(t *testing.T) {
	runChapterModalCases(t, "^TestLinkHistoryRealGUI$", func(t *testing.T) {
		play := func(ctx context.Context, _ *piper.Playback, _ string, _ int, _ func() (tts.Sentence, bool),
			ready func(), _ func(tts.Source), _ piper.DownloadUI) error {
			ready()
			<-ctx.Done()
			return ctx.Err()
		}
		p, journal := openCrossing(t, play)
		gui := startChapterModalGUI(t, p)
		origin := history.Position{}
		short := history.Position{Offset: len("préface.\nOpening\nA [1] and [2] and lost.\n")}
		long := history.Position{Offset: len(crossingStart) + 48*len("Walking.\n")}
		check := func(label string, position history.Position, playing bool) {
			t.Helper()
			waitRealGUI(t, gui.g, gui.loop, label, func() bool {
				return chapterCurrentViewName(gui.g) == "status" && p.Reading().Position == position &&
					p.Narration().Playing == playing && !p.LinkState().Open
			})
		}
		check("initial spread", origin, false)
		gui.send(t, chapterModalTab+chapterModalEnter, "follow short note")
		check("same-page jump", short, false)
		gui.send(t, chapterModalTab+chapterModalEnter, "follow long note")
		check("long note", long, false)
		gui.send(t, ",", "back to short note")
		check("short note", short, false)
		gui.send(t, "s", "narrate")
		check("playing", short, true)
		saved := linkJournal(t, journal)
		gui.send(t, ",."+chapterModalEnter, "ignore both directions and Enter during playback")
		check("still playing", short, true)
		if !bytes.Equal(saved, linkJournal(t, journal)) {
			t.Fatal("narration keys changed the journal")
		}
		gui.send(t, "s.", "stop and immediately go forward")
		check("long note again", long, false)
		gui.send(t, ",", "back")
		check("short note again", short, false)
		gui.send(t, chapterModalBacktab+chapterModalEnter, "try broken link")
		waitRealGUI(t, gui.g, gui.loop, "missing link", func() bool {
			focus := chapterCurrentViewName(gui.g)
			return p.LinkState().Open && p.Reading().Position == short &&
				strings.Contains(realGUIFrameText(gui.g, focus), "Link not found") &&
				!strings.Contains(realGUIFrameText(gui.g, focus+"-frame"), "Follow")
		})
		gui.send(t, chapterModalEsc+",", "cancel and go back")
		check("origin", origin, false)
		gui.send(t, "..", "forward twice")
		check("long note after broken link", long, false)
	})
}

func TestLinkEPUBRealGUI(t *testing.T) {
	runChapterModalCases(t, "^TestLinkEPUBRealGUI$", func(t *testing.T) {
		p := openLinkEPUB(t)
		gui := startChapterModalGUI(t, p)
		wait := func(label string, check func() bool) {
			t.Helper()
			waitRealGUI(t, gui.g, gui.loop, label, check)
		}
		wait("both EPUB pages", func() bool {
			return chapterCurrentViewName(gui.g) == "status" && strings.Contains(realGUIFrameText(gui.g, "left"), "shallow river") &&
				strings.Contains(realGUIFrameText(gui.g, "right"), otherText)
		})
		styled := func() bool {
			t.Helper()
			cells := paintedCells(t, gui)
			var italic, bold, rightPage bool
			for _, cell := range cells {
				if cell.Fg&termbox.AttrUnderline == 0 {
					continue
				}
				if cell.Fg&(termbox.AttrBold-1) != termbox.Attribute(ui.Xterm(75)) {
					t.Fatalf("unexpected link color for %q: %v", cell.Ch, cell.Fg)
				}
				italic = italic || cell.Ch == 'l' && cell.Fg&termbox.AttrCursive != 0
				bold = bold || cell.Ch == 'r' && cell.Fg&termbox.AttrBold != 0
				rightPage = rightPage || cell.Ch == 'A'
			}
			return italic && bold && rightPage
		}
		if !styled() {
			t.Fatal("lost EPUB inline styling")
		}
		before := paintedCells(t, gui)
		gui.send(t, chapterModalTab, "wrapped reference")
		highlighted := paintedCells(t, gui)
		var first, last int
		for i, cell := range before {
			if i%80 >= 40 || cell.Fg&termbox.AttrUnderline == 0 {
				continue
			}
			if first == 0 {
				first = i
			}
			last = i
			got := highlighted[i]
			if got.Bg == cell.Bg || got.Fg&termbox.AttrUnderline == 0 || got.Fg&(termbox.AttrBold|termbox.AttrCursive) != cell.Fg&(termbox.AttrBold|termbox.AttrCursive) {
				t.Fatalf("wrapped cell %d = %+v, was %+v", i, got, cell)
			}
		}
		if first/80 == last/80 || highlighted[(last/80+1)*80+first%80].Ch != '╭' {
			t.Fatal("tooltip did not start below the wrapped label")
		}
		gui.send(t, chapterModalTab, "preview the repeated destination on the right page")
		wait("second reference", func() bool {
			return p.LinkState().Count == 3 && p.LinkState().Index == 2 && p.LinkState().Text == markerText
		})
		right := paintedCells(t, gui)
		for i, cell := range before {
			if i%80 < 40 || cell.Ch != 'A' || cell.Fg&termbox.AttrUnderline == 0 {
				continue
			}
			if right[i].Bg == cell.Bg || right[i+80].Ch != '╭' {
				t.Fatal("right-page occurrence lost its anchor")
			}
		}
		gui.send(t, chapterModalEnter, "follow into the other document")
		want := history.Position{Offset: len(openingText+"\n"+otherText+"\n"+beforeMarker) + 40*len("Walking.\n")}
		wait("inline target", func() bool {
			return chapterCurrentViewName(gui.g) == "status" && p.Reading().Position == want && strings.Contains(realGUIFrameText(gui.g, "left")+realGUIFrameText(gui.g, "right"), "Ford")
		})
		resizeChapterModalTerminal(t, gui, 64, 18, "reflow destination", "status")
		gui.send(t, ",", "return on resized spread")
		wait("origin", func() bool { return p.Reading().Position == (history.Position{}) && p.Reading().CurrentPage == 1 })
		resizeChapterModalTerminal(t, gui, 80, 24, "restore opening spread", "status")
		if !styled() {
			t.Fatal("lost styles on return")
		}
		gui.send(t, "/Ford marker"+chapterModalEnter, "search the same marker")
		wait("search offset", func() bool { return p.SearchState().Preview && p.SearchState().Position == want })
	})
}

func TestLinkChapterHistoryRealGUI(t *testing.T) {
	runChapterModalCases(t, "^TestLinkChapterHistoryRealGUI$", func(t *testing.T) {
		root := t.TempDir()
		t.Setenv("XDG_STATE_HOME", root)
		path := filepath.Join(root, "journey.fb2")
		text := `<FictionBook xmlns:l="http://www.w3.org/1999/xlink"><body>
<section><title><p>Opening</p></title><p>Read <a l:href="#note">note</a>.</p><p id="note">Here.</p>` +
			strings.Repeat("<p>Walking.</p>", 24) + `</section>
<section><title><p>Middle</p></title><p>Find me.</p>` + strings.Repeat("<p>Steps.</p>", 24) + `</section>
<section><title><p>Return</p></title><p>Home.</p></section></body></FictionBook>`
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		note := len("Opening\nRead note.\n")
		middle := note + len("Here.\n") + 24*len("Walking.\n")
		last := middle + len("Middle\nFind me.\n") + 24*len("Steps.\n")
		session, _, err := history.OpenBook(book.Location{Path: path}, "", "")
		if err != nil {
			t.Fatal(err)
		}
		start := middle + len("Middle\n")
		if err := session.AddBookmark(history.Bookmark{Start: start, End: start + len("Find me.")}); err != nil {
			t.Fatal(err)
		}
		if err := session.Close(); err != nil {
			t.Fatal(err)
		}
		p, err := NewAppPresenter(StartupOptions{Path: path})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		gui := startChapterModalGUI(t, p)
		wait := func(label string, check func() bool) {
			t.Helper()
			waitRealGUI(t, gui.g, gui.loop, label, check)
		}
		check := func(label string, offset int) {
			t.Helper()
			wait(label, func() bool {
				return chapterCurrentViewName(gui.g) == "status" && p.Reading().Position == (history.Position{Offset: offset})
			})
		}
		check("opening", 0)
		gui.send(t, chapterModalTab+chapterModalEnter, "follow first link")
		check("note", note)
		gui.send(t, "c"+chapterModalDown, "preview Middle")
		wait("Middle selected", func() bool { return p.Chapters().Selected == "Middle" && p.Reading().Position.Offset == note })
		gui.send(t, chapterModalEnter, "jump to Middle")
		check("Middle", middle)
		gui.send(t, ",", "return to note")
		check("back from chapter", note)
		gui.send(t, "c/Return"+chapterModalEnter, "search chapters")
		wait("Return preview", func() bool {
			return p.Chapters().Selected == "Return" && !p.Chapters().Searching && p.Reading().Position.Offset == note
		})
		journal := filepath.Join(root, "ader", "history.jsonl")
		if err := os.Rename(journal, journal+".saved"); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(journal, 0700); err != nil {
			t.Fatal(err)
		}
		gui.send(t, chapterModalEnter, "fail chapter save")
		wait("chapter error", func() bool {
			return p.Chapters().Open && p.Chapters().Message != "" && p.Reading().Position.Offset == note
		})
		if err := os.Remove(journal); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(journal+".saved", journal); err != nil {
			t.Fatal(err)
		}
		gui.send(t, chapterModalEsc+".", "cancel and go forward")
		check("forward after failed save", middle)
		gui.send(t, ",", "back to note")
		check("note again", note)
		gui.send(t, "/Find me"+chapterModalEnter, "preview search")
		wait("search result", func() bool {
			return p.SearchState().Preview && p.SearchState().Position.Offset == middle+len("Middle\n")
		})
		gui.send(t, chapterModalEnter, "confirm search")
		check("search jump", middle+len("Middle\n"))
		wait("bookmark available", func() bool { return len(p.BookmarkPassages()) == 1 && !p.Selecting() })
		gui.send(t, ".", "forward survived search and bookmark")
		check("forward after search", middle)
		gui.send(t, "B"+chapterModalEnter, "jump to bookmark")
		check("bookmark jump", middle+len("Middle\n"))
		gui.send(t, ",", "back to actual position before Forward")
		check("search passage saved by Forward", middle+len("Middle\n"))
		gui.send(t, ",", "back through chapter")
		check("bookmark did not add history", 0)
		gui.send(t, ".", "forward to the passage")
		check("actual position", middle+len("Middle\n"))
		gui.send(t, "c/Return"+chapterModalEnter+chapterModalEnter, "jump to Return")
		check("Return", last)
		gui.send(t, ".", "discarded forward branch")
		check("still at Return", last)
		gui.send(t, ",", "back to search passage")
		check("search passage after branch", middle+len("Middle\n"))
		good := filepath.Join(root, "new.fb2")
		if err := os.WriteFile(good, []byte("<FictionBook><body><p>New book.</p></body></FictionBook>"), 0600); err != nil {
			t.Fatal(err)
		}
		for _, file := range []string{good, filepath.Join(root, "missing.fb2")} {
			s, _, err := history.OpenBook(book.Location{Path: file}, "", "")
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
		}
		gui.send(t, "r"+chapterModalEnter, "try missing recent book")
		wait("missing book", func() bool { return p.Books().Open && strings.Contains(p.Books().Message, "missing.fb2") })
		gui.send(t, chapterModalEsc+".", "go forward after failed open")
		check("preserved history", last)
		gui.send(t, "r"+chapterModalDown+chapterModalEnter, "replace book")
		wait("new book", func() bool {
			return chapterCurrentViewName(gui.g) == "status" && strings.Contains(realGUIFrameText(gui.g, "left"), "New book.")
		})
		gui.send(t, ",.", "empty history after replacement")
		check("new book origin", 0)
		gui.send(t, "r"+chapterModalDown+chapterModalDown+chapterModalEnter, "reopen journey")
		check("restored journal position", last)
		gui.send(t, ",.", "empty history after reopening")
		check("reopened at Return", last)
		resumed, err := NewAppPresenter(StartupOptions{Resume: true})
		if err != nil {
			t.Fatal(err)
		}
		defer resumed.Close()
		resumed.Resize(80, 24)
		resumed.NavigateHistory(Back)
		resumed.NavigateHistory(Forward)
		if got := resumed.Reading().Position; got != (history.Position{Offset: last}) {
			t.Fatalf("resume = %+v", got)
		}
	})
}

func TestLinkBoundsRealGUI(t *testing.T) {
	if os.Getenv(chapterModalRealGUIEnv) != "1" {
		var output bytes.Buffer
		runRealGUITest(t, t.Name(), 80, 24, []string{chapterModalRealGUIEnv + "=1"}, true, &output)
		for _, text := range []string{"1234567890123456", "界", "Café"} {
			if !strings.Contains(output.String(), text) {
				t.Errorf("terminal missing %q", text)
			}
		}
		return
	}
	root := t.TempDir()
	t.Setenv("XDG_STATE_HOME", root)
	path := filepath.Join(root, "bounds.fb2")
	const text = `<FictionBook xmlns:l="http://www.w3.org/1999/xlink"><body><section>
<p><a l:href="#exact">[1]</a> <a l:href="#wide">[2]</a> <a l:href="#long">[3]</a> <a l:href="#empty">[4]</a></p>
</section></body><body name="notes">
<section id="exact"><p>1234567890123456</p><p>Café</p><p>abcdefghijklmnop</p></section>
<section id="wide"><p>界界界界界界界界界</p></section>
<section id="long"><p>abcdefghijklmnopqr</p><p>1234567890123456</p><p>Another paragraph.</p></section>
<section id="empty"><p> </p></section><section><p>No leak.</p></section></body></FictionBook>`
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := NewAppPresenter(StartupOptions{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	gui := startChapterModalGUI(t, p)
	waitRealGUI(t, gui.g, gui.loop, "opening page", func() bool {
		return chapterCurrentViewName(gui.g) == "status" && strings.Contains(realGUIFrameText(gui.g, "left"), "[4]")
	})
	gui.send(t, chapterModalTab, "open first of four")
	waitRealGUI(t, gui.g, gui.loop, "preview", func() bool { return p.LinkState().Count == 4 })
	focus := realGUIUpdate(t, gui.g, gui.loop, "get focus", func() string { return chapterCurrentViewName(gui.g) })
	resizeChapterModalTerminal(t, gui, 20, 12, "narrow spread with all four references", focus)
	rows := func(want ...string) {
		t.Helper()
		got := realGUIUpdate(t, gui.g, gui.loop, "painted rows", func() []string {
			var result []string
			_, height := gui.g.CurrentView().Size()
			for i := 0; i < height; i++ {
				row := sampleRealGUIRow(gui.g, focus, i)
				result = append(result, strings.TrimRight(realGUICellsText(row.cells), " "))
			}
			return result
		})
		if !slices.Equal(got, want) {
			t.Fatalf("painted rows = %q, want %q", got, want)
		}
	}
	rows("1234567890123456", "Café", "abcdefghijklmnop")
	gui.send(t, chapterModalTab, "oversized wide word")
	rows("界界界界界界界界", "界")
	gui.send(t, chapterModalTab, "oversized word and overflow")
	ellipsis := "…"
	if ui.PaneTextWidth(ellipsis) > 1 {
		ellipsis = "..."
	}
	rows("abcdefghijklmnop", "qr", "1234567890123456"[:16-len([]rune(ellipsis))]+ellipsis)
	gui.send(t, chapterModalTab+chapterModalEnter, "empty anchor")
	rows("Link not found")
	gui.send(t, chapterModalBacktab, "return to long note")
	resizeChapterModalTerminal(t, gui, 80, 24, "reflow excerpt", focus)
	waitRealGUI(t, gui.g, gui.loop, "retained selection", func() bool {
		return p.LinkState().Index == 3 && p.LinkState().Count == 4 && strings.Contains(realGUIFrameText(gui.g, focus), "Another paragraph.")
	})
	gui.send(t, "zT", "ignore unbound and selection-only keys")
	waitRealGUI(t, gui.g, gui.loop, "unchanged preview", func() bool {
		return chapterCurrentViewName(gui.g) == focus && p.LinkState().Index == 3 && p.Reading().Position == (history.Position{}) && p.Reading().Visible == 2
	})
	resizeChapterModalTerminal(t, gui, 19, 7, "dismiss too narrow", "status")
	gui.send(t, chapterModalTab, "cannot open here")
	waitRealGUI(t, gui.g, gui.loop, "reader still focused", func() bool { return chapterCurrentViewName(gui.g) == "status" && !p.LinkState().Open })
	resizeChapterModalTerminal(t, gui, 80, 24, "restore reader", "status")
	gui.send(t, chapterModalTab, "fresh opening")
	waitRealGUI(t, gui.g, gui.loop, "first link again", func() bool { return p.LinkState().Index == 1 })
	resizeChapterModalTerminal(t, gui, 20, 6, "dismiss too short", "status")
	resizeChapterModalTerminal(t, gui, 80, 24, "restore reader", "status")
	gui.send(t, chapterModalTab+chapterModalEsc+chapterModalTab, "cancel and reopen in a single batch")
	waitRealGUI(t, gui.g, gui.loop, "second link", func() bool { return p.LinkState().Index == 2 && chapterCurrentViewName(gui.g) == focus })
	writeRealGUIInput(t, gui.master, "\x03", "quit preview")
	select {
	case <-gui.loop.done:
		if gui.loop.err != gocui.ErrQuit {
			t.Fatalf("quit = %v", gui.loop.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Ctrl+C did not quit")
	}
}

func TestLinkGraphicsRealGUI(t *testing.T) {
	runChapterModalCases(t, "^TestLinkGraphicsRealGUI$", func(t *testing.T) {
		p, _ := openLinkBook(t, nil)
		var data bytes.Buffer
		if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 60, 8))); err != nil {
			t.Fatal(err)
		}
		p.SetBook(&book.Book{Contents: []book.Block{
			{Inlines: []book.Inline{{Text: "Read"}, {Text: "[1]", Link: "#note"}}},
			{Inlines: []book.Inline{{Kind: book.Image, ResourceID: "drawing"}}},
			{ID: "note", Inlines: []book.Inline{{Text: "The note."}}},
		}, Resources: map[string]book.Resource{"drawing": {Data: data.Bytes()}}}, history.Position{})
		var commands bytes.Buffer
		terminal := terminalForTest(p)
		terminal.readerView.Graphics = &TerminalGraphics{Out: &commands}
		gui := startChapterModalTerminal(t, terminal, nil)
		waitRealGUI(t, gui.g, gui.loop, "native illustration", func() bool {
			return chapterCurrentViewName(gui.g) == "status" && strings.Count(commands.String(), "\x1b_Ga=T") == 1
		})
		gui.send(t, chapterModalTab, "hide illustration")
		waitRealGUI(t, gui.g, gui.loop, "preview above illustration", func() bool {
			return p.LinkState().Open && strings.Count(commands.String(), "\x1b_Ga=d") == 1
		})
		gui.send(t, chapterModalTab, "stay open")
		if got := realGUIUpdate(t, gui.g, gui.loop, "inspect native commands", commands.String); strings.Count(got, "\x1b_Ga=T") != 1 {
			t.Fatal("late image covered preview")
		}
		gui.send(t, chapterModalEsc, "restore illustration")
		waitRealGUI(t, gui.g, gui.loop, "reader image restored", func() bool {
			return chapterCurrentViewName(gui.g) == "status" && strings.Count(commands.String(), "\x1b_Ga=T") == 2
		})
	})
}

func TestLinkExcerptRealGUI(t *testing.T) {
	if os.Getenv(chapterModalRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 80, 24, []string{chapterModalRealGUIEnv + "=1", "RUNEWIDTH_EASTASIAN=0"}, true)
		return
	}
	one, two, three := strings.Repeat("a", 56), strings.Repeat("b", 56), strings.Repeat("c", 56)
	exact := one + " " + two + " " + three
	p := openInlineEPUB(t, `<p><a href="#exact">Full</a> <a href="#more">More</a> <a href="#accent">Accent</a></p>
<p id="exact">`+exact+`</p><p id="more">`+exact+` tail</p><p id="accent">`+strings.Repeat("e\u0301", 90)+`</p>`)
	gui := startChapterModalGUI(t, p)
	waitRealGUI(t, gui.g, gui.loop, "opening page", func() bool {
		return chapterCurrentViewName(gui.g) == "status" && strings.Contains(realGUIFrameText(gui.g, "left"), "Full More Accent")
	})
	gui.send(t, chapterModalTab, "open first excerpt")
	for i, want := range [][]string{
		{one, two, three},
		{one, two, three[:55] + "…"},
		{strings.Repeat("é", 56), strings.Repeat("é", 34)},
	} {
		if i > 0 {
			gui.send(t, chapterModalTab, "advance excerpt")
		}
		waitRealGUI(t, gui.g, gui.loop, "selected preview", func() bool {
			return p.LinkState().Count == 3 && p.LinkState().Index == i+1
		})
		got := realGUIUpdate(t, gui.g, gui.loop, "inspect excerpt", func() []string {
			focus := chapterCurrentViewName(gui.g)
			var rows []string
			_, height := gui.g.CurrentView().Size()
			for row := 0; row < height; row++ {
				rows = append(rows, strings.TrimRight(realGUICellsText(sampleRealGUIRow(gui.g, focus, row).cells), " "))
			}
			return rows
		})
		if !slices.Equal(got, want) {
			t.Errorf("excerpt %d = %q, want %q", i+1, got, want)
		}
	}
}

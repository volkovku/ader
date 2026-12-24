//go:build linux

package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ader/internal/book"
	"ader/internal/history"
	"ader/internal/tui/bookmarks"
	"ader/internal/tui/navigationmenu"
	"ader/internal/tui/reader"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
	"github.com/nsf/termbox-go"
)

func TestBookmarkSelectionRealGUI(t *testing.T) {
	runChapterModalCases(t, "^TestBookmarkSelectionRealGUI$", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("XDG_STATE_HOME", dir)
		path := filepath.Join(dir, "passage.fb2")
		const content = "<FictionBook><body><section><p>XЖe\u0301界Z</p></section></body></FictionBook>"
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		open := func() *AppPresenter {
			t.Helper()
			r, err := NewAppPresenter(StartupOptions{Path: path})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(r.Close)
			return r
		}
		r := open()
		gui := startChapterModalGUI(t, r)
		waitRealGUI(t, gui.g, gui.loop, "initial reader", func() bool {
			return strings.Contains(realGUIFrameText(gui.g, "left"), "XЖe\u0301界")
		})
		gui.send(t, "v]"+chapterModalLeft+"v"+strings.Repeat(chapterModalLeft, 3), "select backwards")
		before := realGUIUpdate(t, gui.g, gui.loop, "selection", r.Reading)
		if got := realGUIUpdate(t, gui.g, gui.loop, "selected text", r.Selection); got.Text != "Жe\u0301界" {
			t.Fatalf("selection = %+v", got)
		}
		gui.send(t, "bBb", "save bookmark, ignore B and skip an empty save")
		saved := realGUIUpdate(t, gui.g, gui.loop, "saved selection", func() bool {
			return r.Selection() == (SelectionState{Active: true, Page: 1, Column: 8}) && textSelectionCaretAt(gui.g, "left", 8, 0) && r.Reading() == before && chapterModalReverseRows(sampleChapterPane(gui.g, "left")) == 0
		})
		if !saved {
			t.Fatal("b did not collapse to the end of the reversed range and retain selection focus")
		}
		paint := func(r *AppPresenter) string {
			return new(reader.ReaderView).PageText(&r.Reader, 1, r.PageWidth, reader.Presentation{})
		}
		highlight := func(r *AppPresenter, text string) string {
			return ui.PaneCells(ui.AnsiText(text, r.PageTheme.FocusColor|gocui.AttrItalic))
		}
		if got := realGUIUpdate(t, gui.g, gui.loop, "painted text", func() string { return paint(r) }); !strings.Contains(got, "X"+highlight(r, "Жe\u0301界")+"Z") {
			t.Fatalf("saved passage = %q", got)
		}

		reopened := open()
		reopened.Resize(12, 24)
		if got := paint(reopened); !strings.Contains(got, "X\n"+highlight(reopened, "Ж")+"\n"+highlight(reopened, "e\u0301")+"\n"+highlight(reopened, "界")+"\nZ") {
			t.Fatalf("reopened passage after reflow = %q", got)
		}
		session, _, err := history.OpenBook(book.Location{Path: path}, "", "")
		if err != nil {
			t.Fatal(err)
		}
		defer session.Close()
		marks, err := session.Bookmarks()
		if err != nil || !slices.Equal(marks, []history.Bookmark{{Start: 1, End: 9}}) {
			t.Fatalf("bookmarks = %v, error %v", marks, err)
		}
		gui.send(t, chapterModalRight+"\x1b[1;2D", "advance without Shift lock, then extend from the fresh anchor")
		if got := realGUIUpdate(t, gui.g, gui.loop, "new range", r.Selection); got.Text != "Z" || got.Column != 8 {
			t.Fatalf("next selection = %+v", got)
		}
		gui.send(t, "bqB", "save another passage, exit selection, then open Bookmarks")
		waitRealGUI(t, gui.g, gui.loop, "two adjacent bookmarks", func() bool {
			return chapterCurrentViewName(gui.g) == bookmarks.Pane && strings.Contains(realGUIFrameText(gui.g, bookmarks.Pane), "Z")
		})
	})
}

func TestBookmarkRetryRealGUI(t *testing.T) {
	runChapterModalCases(t, "^TestBookmarkRetryRealGUI$", func(t *testing.T) {
		started := make(chan context.Context, 1)
		r := newBrowserTranslationReader(t, StartupOptions{
			BrowserTranslationURL: func(ctx context.Context, text string) (string, error) {
				started <- ctx
				<-ctx.Done()
				return "", ctx.Err()
			},
		}, "one two")
		gui := startChapterModalGUI(t, r)
		waitRealGUI(t, gui.g, gui.loop, "initial reader", func() bool { return chapterCurrentViewName(gui.g) == "status" })
		gui.send(t, "bvb"+chapterModalRight+chapterModalRight+chapterModalRight+"\x1b[1;2Cb", "ignore empty and whitespace ranges")
		if got := realGUIUpdate(t, gui.g, gui.loop, "whitespace", r.Selection); got.Text != " " || !got.Active {
			t.Fatalf("selection = %+v", got)
		}
		gui.send(t, chapterModalEsc+"vv]T", "select and start translation")
		var request context.Context
		select {
		case request = <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("translation did not start")
		}
		journal := filepath.Join(os.Getenv("XDG_STATE_HOME"), "ader", "history.jsonl")
		if err := os.Rename(journal, journal+".saved"); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(journal, 0700); err != nil {
			t.Fatal(err)
		}
		snapshot := func() [2]any { return [2]any{r.Selection(), r.Reading()} }
		before := realGUIUpdate(t, gui.g, gui.loop, "before failed write", snapshot)
		gui.send(t, "b", "first failed write")
		waitRealGUI(t, gui.g, gui.loop, "first retry diagnostic", func() bool { return strings.Contains(realGUIFrameText(gui.g, "book-status"), "b Retry") })
		gui.send(t, chapterModalLeft, "check the Shift lock after failure")
		if got := realGUIUpdate(t, gui.g, gui.loop, "locked selection", r.Selection); got.Text != "one tw" {
			t.Fatalf("selection after failure = %+v", got)
		}
		gui.send(t, chapterModalRight+"T", "restore the selection and restart translation")
		select {
		case request = <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("translation did not restart")
		}
		gui.send(t, "b", "fail write")
		if got := realGUIUpdate(t, gui.g, gui.loop, "after failed write", snapshot); got != before {
			t.Fatalf("before %v after %v", before, got)
		}
		waitRealGUI(t, gui.g, gui.loop, "bookmark retry diagnostic", func() bool { return strings.Contains(realGUIFrameText(gui.g, "book-status"), "b Retry") })
		if err := os.Remove(journal); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(journal+".saved", journal); err != nil {
			t.Fatal(err)
		}
		select {
		case <-request.Done():
			t.Fatal("failed bookmark canceled translation")
		default:
		}
		gui.send(t, "b", "retry")
		select {
		case <-request.Done():
		case <-time.After(2 * time.Second):
			t.Fatal("bookmark did not cancel browser request")
		}
		waitRealGUI(t, gui.g, gui.loop, "focus after retry", func() bool {
			return r.Selection() == (SelectionState{Active: true, Page: 1, Column: 9}) && textSelectionCaretAt(gui.g, "left", 9, 0) && r.SelectionDiagnostic() == ""
		})
	})
}

func TestBookmarksNavigationRealGUI(t *testing.T) {
	runChapterModalCases(t, "^TestBookmarksNavigationRealGUI$", func(t *testing.T) {
		r := newBrowserTranslationReader(t, StartupOptions{}, "first text", "second text", "third text")
		gui := startChapterModalGUI(t, r)
		waitRealGUI(t, gui.g, gui.loop, "reader", func() bool { return chapterCurrentViewName(gui.g) == "status" })
		gui.send(t, "oB", "open empty bookmarks")
		empty := realGUIUpdate(t, gui.g, gui.loop, "empty dialog", func() bool {
			return chapterCurrentViewName(gui.g) == bookmarks.Pane && strings.Contains(realGUIFrameText(gui.g, bookmarks.Pane), "No bookmarks") && !chapterViewPresent(gui.g, bookmarks.Preview) && !chapterViewPresent(gui.g, navigationmenu.Pane)
		})
		if !empty {
			t.Fatal("oB did not replace Navigation with empty Bookmarks")
		}
		gui.send(t, chapterModalEnter+"dq"+chapterModalEsc+"v}b", "ignore empty actions and save a passage")
		if got := realGUIUpdate(t, gui.g, gui.loop, "forward selection", r.Selection); got != (SelectionState{Active: true, Page: 1, Column: 12}) {
			t.Fatalf("after forward save = %+v", got)
		}
		gui.send(t, chapterModalEsc+"B", "exit selection and open bookmarks")
		waitRealGUI(t, gui.g, gui.loop, "bookmarks preview", func() bool {
			return chapterCurrentViewName(gui.g) == bookmarks.Pane && strings.TrimSpace(realGUIFrameText(gui.g, bookmarks.Preview)) == "first text"
		})
		gui.send(t, chapterModalEsc+"v]}b"+chapterModalEsc+"o"+chapterModalDown+chapterModalEnter, "save a second passage and choose Bookmarks")
		waitRealGUI(t, gui.g, gui.loop, "two bookmarks", func() bool {
			pane := realGUIFrameText(gui.g, bookmarks.Pane)
			return strings.Index(pane, "first text") >= 0 && strings.Index(pane, "second text") > strings.Index(pane, "first text") &&
				strings.Contains(pane, ". 1") && strings.HasPrefix(chapterModalReverseText(sampleChapterPane(gui.g, bookmarks.Pane)), "first text")
		})
		cells := paintedCells(t, gui)
		if cells[3*80].Ch != '╭' || cells[20*80+79].Ch != '╯' || cells[3*80].Fg != termbox.Attribute(r.PageTheme.FocusColor) || cells[0].Fg == termbox.Attribute(r.PageTheme.PageBorder) {
			t.Fatal("dialog geometry or shading")
		}
		gui.send(t, chapterModalEsc+"vB", "ignore B while selecting")
		waitRealGUI(t, gui.g, gui.loop, "selection focus", func() bool { return gui.g.Cursor && !chapterViewPresent(gui.g, bookmarks.Pane) })
	})
}

func TestBookmarkSearchRealGUI(t *testing.T) {
	runChapterModalCases(t, "^TestBookmarkSearchRealGUI$", func(t *testing.T) {
		word := strings.Repeat("界", 37)
		r := newBrowserTranslationReader(t, StartupOptions{}, "one", "two", "three", "four", "five", word+" hidden", "seven", word+"XD", "nine")
		r.Resize(80, 24)
		for i := 8; i >= 0; i-- {
			if err := r.SetReadingPage(1, history.Position{}); err != nil {
				t.Fatal(err)
			}
			r.SelectionInput(StartSelection, false)
			for j := 0; j <= i; j++ {
				r.SelectionInput(SelectionParagraphEnd, false)
			}
			r.SelectionInput(SelectionParagraphStart, false)
			r.SelectionInput(SelectionParagraphEnd, true)
			if !r.BookmarkSelection() {
				t.Fatalf("save paragraph %d", i)
			}
			r.SelectionInput(EndSelection, false)
		}
		gui := startChapterModalGUI(t, r)
		waitRealGUI(t, gui.g, gui.loop, "reader", func() bool { return chapterCurrentViewName(gui.g) == "status" })
		selected := func() string {
			return strings.TrimSpace(chapterModalReverseText(sampleChapterPane(gui.g, bookmarks.Pane)))
		}
		gui.send(t, "B"+chapterModalDown+chapterModalPgDn, "queue move and page")
		if got := realGUIUpdate(t, gui.g, gui.loop, "second page", selected); !strings.HasPrefix(got, "five") {
			t.Fatalf("selected = %q", got)
		}
		waitRealGUI(t, gui.g, gui.loop, "both arrows", func() bool { return strings.HasSuffix(realGUIFrameText(gui.g, bookmarks.Pane), "↑↓") })
		gui.send(t, "/hidde"+chapterModalPgDn+"\x1b[3~"+"d\x7fn?", "edit query and show Help")
		waitRealGUI(t, gui.g, gui.loop, "help", func() bool { return chapterCurrentViewName(gui.g) == HelpPane })
		gui.send(t, chapterModalEsc, "return to search")
		waitRealGUI(t, gui.g, gui.loop, "preserved query", func() bool {
			return chapterCurrentViewName(gui.g) == bookmarks.Pane && strings.Contains(realGUIFrameText(gui.g, bookmarks.Pane), "/hidden") && strings.HasPrefix(selected(), "five")
		})
		gui.send(t, chapterModalEnter, "search beyond label")
		waitRealGUI(t, gui.g, gui.loop, "full passage", func() bool {
			rows, ok := chapterPaneCellRows(gui.g, bookmarks.Preview)
			return ok && strings.TrimSpace(rows[1]) == word && strings.TrimSpace(rows[2]) == "hidden" && !strings.Contains(selected(), "hidden")
		})
		gui.send(t, "/XD"+chapterModalEnter, "search longer word")
		waitRealGUI(t, gui.g, gui.loop, "wrapped word", func() bool {
			rows, ok := chapterPaneCellRows(gui.g, bookmarks.Preview)
			return ok && strings.TrimSpace(rows[1]) == word && strings.TrimSpace(rows[2]) == "XD"
		})
		gui.send(t, "/["+chapterModalEnter, "invalid expression")
		waitRealGUI(t, gui.g, gui.loop, "error", func() bool {
			return strings.Contains(realGUIFrameText(gui.g, bookmarks.Pane), "Invalid search pattern")
		})
		gui.send(t, "/e"+chapterModalEnter+"Nn", "repeat and wrap")
		waitRealGUI(t, gui.g, gui.loop, "last passage", func() bool { return strings.HasPrefix(selected(), "nine") })
		resizeChapterModalTerminal(t, gui, 8, 7, "minimum size", bookmarks.Pane)
		gui.send(t, chapterModalPgUp+chapterModalPgUp, "two single-row pages")
		waitRealGUI(t, gui.g, gui.loop, "minimum geometry", func() bool {
			return !chapterViewPresent(gui.g, bookmarks.Preview) && strings.HasSuffix(realGUIFrameText(gui.g, bookmarks.Pane), "↑↓") &&
				libraryScrollbarColumn(realGUIFrameText(gui.g, bookmarks.Pane+"-frame")) == "╮│▓│││╯"
		})
		gui.send(t, "/abc?", "help in narrow window")
		waitRealGUI(t, gui.g, gui.loop, "compact help", func() bool { return chapterCurrentViewName(gui.g) == HelpPane })
		resizeChapterModalTerminal(t, gui, 7, 7, "dismiss undersized dialogs", readerRoute)
		gui.send(t, "B", "reject direct shortcut below minimum")
		waitRealGUI(t, gui.g, gui.loop, "reader restored", func() bool {
			return chapterCurrentViewName(gui.g) == readerRoute && !chapterViewPresent(gui.g, HelpPane) && !chapterViewPresent(gui.g, bookmarks.Pane)
		})
	})
}

func TestBookmarkActionsRealGUI(t *testing.T) {
	runChapterModalCases(t, "^TestBookmarkActionsRealGUI$", func(t *testing.T) {
		r := newBrowserTranslationReader(t, StartupOptions{}, "one", "two", "three")
		gui := startChapterModalGUI(t, r)
		waitRealGUI(t, gui.g, gui.loop, "reader", func() bool { return chapterCurrentViewName(gui.g) == "status" })
		gui.send(t, "v}b"+chapterModalRight+"}b"+chapterModalRight+"}b"+chapterModalEsc+"B"+chapterModalDown, "save three marks and select the second")
		selected := func() string {
			return strings.TrimSpace(chapterModalReverseText(sampleChapterPane(gui.g, bookmarks.Pane)))
		}
		waitRealGUI(t, gui.g, gui.loop, "second entry", func() bool { return strings.HasPrefix(selected(), "two") })
		journal := filepath.Join(os.Getenv("XDG_STATE_HOME"), "ader", "history.jsonl")
		if err := os.Rename(journal, journal+".saved"); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(journal, 0700); err != nil {
			t.Fatal(err)
		}
		before := realGUIUpdate(t, gui.g, gui.loop, "before failure", r.Reading)
		for _, key := range []string{"d", chapterModalEnter} {
			gui.send(t, key, "failed write")
			got := realGUIUpdate(t, gui.g, gui.loop, "retained selection and position", func() bool {
				return chapterCurrentViewName(gui.g) == bookmarks.Pane && strings.HasPrefix(selected(), "two") && r.Reading() == before && strings.Contains(realGUIFrameText(gui.g, bookmarks.Pane), "Retry")
			})
			if !got {
				t.Fatalf("failure at %q did not retain selection and show a retry diagnostic", key)
			}
		}
		if err := os.Remove(journal); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(journal+".saved", journal); err != nil {
			t.Fatal(err)
		}
		gui.send(t, chapterModalEnter, "jump to second mark")
		waitRealGUI(t, gui.g, gui.loop, "jump saved", func() bool {
			return chapterCurrentViewName(gui.g) == readerRoute && r.Reading().Position == (history.Position{Offset: 4})
		})
		open := func() *AppPresenter {
			t.Helper()
			opened, err := NewAppPresenter(StartupOptions{Resume: true})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(opened.Close)
			opened.Resize(80, 24)
			return opened
		}
		if got := open().Reading().Position; got != (history.Position{Offset: 4}) {
			t.Fatalf("resumed position = %+v", got)
		}
		gui.send(t, "B/two"+chapterModalEnter+"d", "confirm search and remove the selected item")
		waitRealGUI(t, gui.g, gui.loop, "next entry selected", func() bool {
			return strings.HasPrefix(selected(), "three") && !strings.Contains(realGUIFrameText(gui.g, bookmarks.Pane), "two")
		})
		gui.send(t, "\x1b[3~", "delete last entry")
		waitRealGUI(t, gui.g, gui.loop, "previous entry selected", func() bool { return strings.HasPrefix(selected(), "one") })
		gui.send(t, "d", "remove final mark")
		waitRealGUI(t, gui.g, gui.loop, "empty dialog", func() bool {
			return strings.Contains(realGUIFrameText(gui.g, bookmarks.Pane), "No bookmarks") && !chapterViewPresent(gui.g, bookmarks.Preview)
		})
		gui.send(t, chapterModalEsc+"v", "return to selection")
		waitRealGUI(t, gui.g, gui.loop, "selection restored", func() bool { return gui.g.Cursor && !chapterViewPresent(gui.g, bookmarks.Pane) })
		reopened := open()
		if got := reopened.BookmarkPassages(); len(got) != 0 {
			t.Fatalf("deleted marks restored %v", got)
		}
		if got := new(reader.ReaderView).PageText(&reopened.Reader, 1, reopened.PageWidth, reader.Presentation{}); strings.Contains(got, "\x1b[") {
			t.Fatalf("paint after removal = %q", got)
		}
	})
}

func TestBookmarkHelpRealGUI(t *testing.T) {
	runChapterModalCases(t, "^TestBookmarkHelpRealGUI$", func(t *testing.T) {
		r := newBrowserTranslationReader(t, StartupOptions{}, "text")
		gui := startChapterModalGUI(t, r)
		waitRealGUI(t, gui.g, gui.loop, "reader", func() bool { return chapterCurrentViewName(gui.g) == readerRoute })
		for _, step := range []struct{ keys, want string }{
			{"?", "Open Bookmarks"},
			{chapterModalEsc + "v?", "Bookmark selection"},
			{chapterModalEsc + chapterModalEsc + "B?", "Delete"},
			{chapterModalEsc + "/?", "Backspace"},
		} {
			gui.send(t, step.keys, "open contextual help")
			got := realGUIUpdate(t, gui.g, gui.loop, "help text", func() string { return realGUIFrameText(gui.g, HelpPane) })
			if !strings.Contains(got, step.want) {
				t.Fatalf("help after %q = %q, want %q", step.keys, got, step.want)
			}
		}
	})
}

func TestBookmarkEastAsianRealGUI(t *testing.T) {
	if os.Getenv(chapterModalRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 8, 7, []string{chapterModalRealGUIEnv + "=1", "RUNEWIDTH_EASTASIAN=1"}, true)
		return
	}
	r := newBrowserTranslationReader(t, StartupOptions{}, "甲", "乙", "丙")
	r.Resize(80, 24)
	for i := 0; i < 3; i++ {
		r.SelectionInput(StartSelection, false)
		for j := 0; j <= i; j++ {
			r.SelectionInput(SelectionParagraphEnd, false)
		}
		r.SelectionInput(SelectionParagraphStart, false)
		r.SelectionInput(SelectionParagraphEnd, true)
		if !r.BookmarkSelection() {
			t.Fatalf("save paragraph %d", i)
		}
		r.SelectionInput(EndSelection, false)
	}
	gui := startChapterModalGUI(t, r)
	waitRealGUI(t, gui.g, gui.loop, "reader", func() bool { return chapterCurrentViewName(gui.g) == readerRoute })
	gui.send(t, "B"+chapterModalPgDn, "single-row page")
	waitRealGUI(t, gui.g, gui.loop, "fallback indicators", func() bool {
		return strings.HasSuffix(realGUIFrameText(gui.g, bookmarks.Pane), "^v") && strings.Contains(realGUIFrameText(gui.g, bookmarks.Pane+"-frame"), "#\n")
	})
}

func TestBookmarkOffscreenRealGUI(t *testing.T) {
	runChapterModalCases(t, "^TestBookmarkOffscreenRealGUI$", func(t *testing.T) {
		r := newBrowserTranslationReader(t, StartupOptions{}, "a", "b", "界")
		Themes[r.themeIndex] = Theme{PagePadding: ui.Padding{Left: 2, Right: 1}, FocusColor: gocui.ColorGreen}
		r.Resize(13, 5)
		if err := r.SetReadingPage(2, history.Position{Offset: 2}); err != nil {
			t.Fatal(err)
		}
		gui := startChapterModalGUI(t, r)
		resizeChapterModalTerminal(t, gui, 13, 5, "odd-width spread", readerRoute)
		gui.send(t, "v"+chapterModalDown+chapterModalRight+"v"+chapterModalUp+chapterModalUp, "extend backwards from the right margin")
		waitRealGUI(t, gui.g, gui.loop, "off-screen endpoint", func() bool {
			return r.Reading().CurrentPage == 1 && r.Selection().Text == "b\n界" && textSelectionCaretAt(gui.g, "left", 0, 0)
		})
		savePosition := realGUIUpdate(t, gui.g, gui.loop, "fail only the position save", func() func(history.Position, float64) error {
			save := r.SavePosition
			r.SavePosition = func(history.Position, float64) error { return errors.New("position unavailable") }
			return save
		})
		gui.send(t, "bBb", "save, ignore B and skip an empty save")
		got := realGUIUpdate(t, gui.g, gui.loop, "collapsed endpoint", func() [3]any {
			return [3]any{r.Selection(), r.Reading().CurrentPage, textSelectionCaretAt(gui.g, "right", 0, 0)}
		})
		want := [3]any{SelectionState{Active: true, Page: 3, Column: 2}, 2, true}
		if got != want {
			t.Fatalf("caret after bookmark = %+v, want %+v", got, want)
		}
		reopened, err := NewAppPresenter(StartupOptions{Resume: true})
		if err != nil {
			t.Fatal(err)
		}
		defer reopened.Close()
		reopened.Resize(13, 5)
		if entries := reopened.BookmarkPassages(); len(entries) != 1 || entries[0].Range != (history.Bookmark{Start: 1, End: 7}) {
			t.Fatalf("saved passage = %+v", entries)
		}
		realGUIUpdate(t, gui.g, gui.loop, "restore position saves", func() bool { r.SavePosition = savePosition; return true })
		gui.send(t, chapterModalUp, "follow the new goal column without Shift lock")
		if got := realGUIUpdate(t, gui.g, gui.loop, "column after moving up", r.Selection); got != (SelectionState{Active: true, Page: 2, Column: 1}) {
			t.Fatalf("after moving up = %+v", got)
		}
		gui.send(t, "\x1b[1;2B", "extend down from the fresh anchor")
		if got := realGUIUpdate(t, gui.g, gui.loop, "next selection", r.Selection); got.Text != "界" || got.Page != 3 || got.Column != 2 {
			t.Fatalf("after extending down = %+v", got)
		}
	})
}

//go:build linux

package tui

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"ader/internal/piper"
	"ader/internal/tts"
	"ader/internal/tui/navigationmenu"
	"ader/internal/tui/ui"
	"github.com/jroimartin/gocui"
	"github.com/nsf/termbox-go"
)

func TestNavigationBackdropRealGUI(t *testing.T) {
	runChapterModalCases(t, "^TestNavigationBackdropRealGUI$", func(t *testing.T) {
		r, _ := newChapterModalReader(t, []string{"First chapter", "Second chapter"}, true, 0)
		r.themeIndex = ThemeIndexForID(os.Getenv(chapterModalCaseEnv))
		theme := r.activeTheme()
		gui := startChapterModalGUI(t, r)
		waitChapterModalInitialLayout(t, gui, r, "reader ready")
		before := paintedCells(t, gui)
		gui.send(t, "o", "open Navigation")
		menu := paintedCells(t, gui)
		for i, cell := range menu {
			x, y := i%80, i/80
			if x >= 26 && x < 54 && y >= 7 && y < 17 {
				continue
			}
			original := before[i]
			if cell.Ch != original.Ch || cell.Fg&^511 != original.Fg&^511 || cell.Bg&^511 != original.Bg&^511 {
				t.Fatalf("reader cell (%d,%d) changed glyph or style: %+v to %+v", x, y, original, cell)
			}
			if cell.Ch != ' ' && cell.Fg == original.Fg {
				t.Fatalf("reader cell (%d,%d) still has full color: %+v", x, y, cell)
			}
		}
		if menu[7*80+26].Ch != '╭' || menu[8*80+28].Fg != termbox.Attribute(theme.FooterText)|termbox.AttrReverse ||
			menu[8*80+28].Bg != termbox.Attribute(theme.FooterBackground) {
			t.Fatal("Navigation lost its frame or selected row colors")
		}
		if theme.ID == "catppuccin-latte" && ui.XtermPalette[menu[0].Bg-1][0] >= 200 {
			t.Fatal("light theme backdrop is too bright")
		}
		if !slices.Equal(menu, paintedCells(t, gui)) {
			t.Fatal("redraw changed Navigation colors")
		}
		gui.send(t, chapterModalEsc, "dismiss Navigation")
		if !slices.Equal(before, paintedCells(t, gui)) {
			t.Fatal("Escape did not restore the reader exactly")
		}
		gui.send(t, "o", "reopen Navigation")
		resizeChapterModalTerminal(t, gui, 16, 8, "minimum geometry", navigationmenu.Pane)
		compact := paintedCells(t, gui)
		if compact[0].Ch != '╭' || compact[127].Ch != '╯' || compact[17].Fg != termbox.Attribute(theme.FooterText)|termbox.AttrReverse {
			t.Fatal("minimum Navigation lost frame or selection")
		}
		resizeChapterModalTerminal(t, gui, 16, 7, "dismiss on resize", readerRoute)
		resizeChapterModalTerminal(t, gui, 80, 24, "restore geometry", readerRoute)
		if !slices.Equal(before, paintedCells(t, gui)) {
			t.Fatal("resize did not restore the reader exactly")
		}
	}, DefaultThemeID, "catppuccin-latte")
}

func paintedCells(t *testing.T, gui *chapterModalGUI) []termbox.Cell {
	t.Helper()
	return realGUIUpdate(t, gui.g, gui.loop, "read painted cells", func() []termbox.Cell {
		return slices.Clone(termbox.CellBuffer())
	})
}

func TestNavigationMenuRealGUI(t *testing.T) {
	runChapterModalCases(t, "^TestNavigationMenuRealGUI$", func(t *testing.T) {
		r, saves := newChapterModalReader(t, []string{"First chapter", "Second chapter"}, true, 0)
		if os.Getenv(chapterModalCaseEnv) == "unloaded" {
			r.Reader = Reader{}
		}
		gui := startChapterModalGUI(t, r)
		waitRealGUI(t, gui.g, gui.loop, "reader focus", func() bool { return chapterCurrentViewName(gui.g) == readerRoute })
		checkSelection := func(label, selected string, width int) {
			t.Helper()
			waitRealGUI(t, gui.g, gui.loop, label, func() bool {
				g := gui.g
				if chapterCurrentViewName(g) != navigationmenu.Pane || !strings.HasPrefix(realGUIFrameText(g, navigationmenu.Pane+"-frame"), "╭"+strings.Repeat("─", width-2)+"╮") {
					return false
				}
				x0, y0, x1, y1, err := g.ViewPosition(navigationmenu.Pane + "-frame")
				w, h := g.Size()
				height := min(h, 10)
				if x0+1 != (w-width)/2 || y0+1 != (h-height)/2 || x1-x0-1 != width || y1-y0-1 != height || err != nil {
					return false
				}
				highlight := chapterModalReverseText(sampleChapterPane(g, navigationmenu.Pane))
				return len(highlight) == width-2 && strings.HasPrefix(strings.TrimSpace(highlight), selected+" ")
			})
		}
		checkWrap := func(first string) {
			t.Helper()
			checkSelection("first available item is selected", first, 28)
			gui.send(t, chapterModalUp, "wrap from the first item to Exit")
			checkSelection("Up selects Exit", "Exit", 28)
			gui.send(t, chapterModalDown, "wrap from Exit to the first item")
			checkSelection("Down selects the first available item", first, 28)
		}
		checkExit := func(keys string) {
			t.Helper()
			writeRealGUIInput(t, gui.master, keys, "Exit from Navigation")
			select {
			case <-gui.loop.done:
				if !errors.Is(gui.loop.err, gocui.ErrQuit) {
					t.Fatalf("Exit error = %v, want ErrQuit", gui.loop.err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("Exit did not stop MainLoop")
			}
		}
		if !r.Loaded {
			gui.send(t, chapterModalEsc, "open Navigation without a book")
			checkWrap("Recent books")
			gui.send(t, "cB", "ignore unavailable Chapters and Bookmarks shortcuts")
			checkSelection("unavailable Chapters cannot be selected", "Recent books", 28)
			checkExit(strings.Repeat(chapterModalDown, 4) + chapterModalEnter)
			return
		}
		before := gui.snapshot(t, r, saves, "before opening Navigation")
		gui.send(t, "vorfL", "ignore navigation shortcuts during selection")
		waitRealGUI(t, gui.g, gui.loop, "selection retains focus", func() bool { return gui.g.Cursor && chapterCurrentViewName(gui.g) != navigationmenu.Pane })
		gui.send(t, chapterModalEsc, "Escape ends selection")
		waitRealGUI(t, gui.g, gui.loop, "reader owns focus after first Escape", func() bool { return !gui.g.Cursor && chapterCurrentViewName(gui.g) == readerRoute })
		gui.send(t, chapterModalEsc+chapterModalDown+chapterModalDown+"jl", "Escape opens Navigation and queued input reaches it")
		checkSelection("queued Down selects Recent books", "Recent books", 28)
		paintedRows := realGUIUpdate(t, gui.g, gui.loop, "sample the painted Navigation rows", func() []string {
			x0, y0, x1, _, err := gui.g.ViewPosition(navigationmenu.Pane)
			if err != nil {
				t.Error(err)
				return nil
			}
			width, _ := termbox.Size()
			cells := termbox.CellBuffer()
			theme := r.activeTheme()
			for i, key := range "cBrfLtq" {
				row := (y0 + 1 + i) * width
				if key == 'q' {
					row += width
				}
				label, shortcut := cells[row+x0+2], cells[row+x1-2]
				wantLabel, wantShortcut := termbox.Attribute(theme.FooterText), termbox.Attribute(theme.FocusColor)
				if key == 'r' {
					wantLabel |= termbox.AttrReverse
					wantShortcut = wantLabel
					for _, cell := range cells[row+x0+1 : row+x1] {
						if cell.Fg != wantLabel || cell.Bg != termbox.Attribute(theme.FooterBackground) {
							t.Errorf("selected menu row has inconsistent colors at %q: fg=%v bg=%v", cell.Ch, cell.Fg, cell.Bg)
						}
					}
				}
				if label.Fg != wantLabel || shortcut.Ch != key || shortcut.Fg != wantShortcut {
					t.Errorf("menu row %c colors = %v, %v, want %v, %v", key, label.Fg, shortcut.Fg, wantLabel, wantShortcut)
				}
			}
			rows, _ := chapterPaneCellRows(gui.g, navigationmenu.Pane)
			for i, row := range rows {
				rows[i] = strings.TrimSpace(row)
			}
			return rows
		})
		wantRows := []string{"Chapters               c", "Bookmarks              B", "Recent books           r", "File System            f", "Library                L", "Themes                 t", strings.Repeat("─", 26), "Exit                   q"}
		if !slices.Equal(paintedRows, wantRows) {
			t.Fatalf("painted Navigation menu rows = %q, want %q", paintedRows, wantRows)
		}
		gui.send(t, chapterModalDown+chapterModalDown, "move to Library")
		checkSelection("Library is selected", "Library", 28)
		gui.send(t, chapterModalDown, "move to Themes")
		checkSelection("Themes follows Library", "Themes", 28)
		gui.send(t, chapterModalDown, "move past the separator")
		checkSelection("Down selects Exit directly", "Exit", 28)
		gui.send(t, chapterModalUp, "move back past the separator")
		checkSelection("Up selects Themes directly", "Themes", 28)
		gui.send(t, chapterModalEnter, "open Themes from the selected item")
		waitRealGUI(t, gui.g, gui.loop, "Themes replaces Navigation", func() bool {
			return chapterCurrentViewName(gui.g) == ThemePickerPane && r.Themes().Open &&
				!chapterViewPresent(gui.g, navigationmenu.Pane) && !chapterViewPresent(gui.g, navigationmenu.Pane+"-frame")
		})
		gui.send(t, chapterModalEsc+"o"+chapterModalDown+chapterModalDown, "close Themes and reopen Navigation")
		checkSelection("Recent books is selected", "Recent books", 28)
		resizeChapterModalTerminal(t, gui, 16, 9, "Navigation at minimum width", navigationmenu.Pane)
		checkSelection("minimum width preserves selection", "Recent books", 16)
		resizeChapterModalTerminal(t, gui, 16, 8, "Navigation at minimum geometry", navigationmenu.Pane)
		checkSelection("minimum geometry preserves selection", "Recent books", 16)
		compact := realGUIUpdate(t, gui.g, gui.loop, "minimum-width shortcuts", func() []string {
			rows, _ := chapterPaneCellRows(gui.g, navigationmenu.Pane)
			return rows
		})
		if !slices.Equal(compact, []string{"Chapters     c", "Bookmarks    B", "Recent books r", "File System  f", "Library      L", "Themes       t"}) {
			t.Fatalf("minimum-width menu = %q", compact)
		}
		resizeChapterModalTerminal(t, gui, 16, 7, "undersized Navigation closes", readerRoute)
		resizeChapterModalTerminal(t, gui, 80, 24, "restore reader geometry", readerRoute)
		after := gui.snapshot(t, r, saves, "after resize")
		if after.position != before.position || after.currentPage != before.currentPage || after.saves != nil {
			t.Fatalf("Navigation changed reading state, before %+v, after %+v", before.position, after.position)
		}
		gui.send(t, "o"+chapterModalEnter+chapterModalDown, "open Navigation, select Chapters, move within Chapters")
		waitRealGUI(t, gui.g, gui.loop, "Chapters replaces Navigation and receives queued Down", func() bool {
			return chapterCurrentViewName(gui.g) == ChapterPane && r.Chapters().Selected == "Second chapter" &&
				!chapterViewPresent(gui.g, navigationmenu.Pane) && !chapterViewPresent(gui.g, navigationmenu.Pane+"-frame")
		})
		gui.send(t, "/o", "type o in Chapters search")
		waitRealGUI(t, gui.g, gui.loop, "o reaches Chapters search", func() bool { return r.Chapters().Query == "o" })
		gui.send(t, chapterModalEsc, "close Chapters")
		requireChapterModalClosed(t, "Chapters returns to reader", gui.snapshot(t, r, saves, "after Chapters close"))
		gui.send(t, "o", "reopen Navigation")
		checkWrap("Chapters")
		checkExit("q")
	}, "loaded", "unloaded")
}

func TestNavigationShortcutsRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestNavigationShortcutsRealGUI", func(t *testing.T) {
		r, _ := newChapterModalReader(t, []string{"First chapter", "Second chapter"}, true, 0)
		gui := startChapterModalGUI(t, r)
		waitRealGUI(t, gui.g, gui.loop, "reader focus", func() bool { return chapterCurrentViewName(gui.g) == readerRoute })
		for _, prefix := range []string{"", "o"} {
			for _, shortcut := range []struct{ key, title string }{
				{"c", "Chapters"}, {"r", "Recent books"}, {"f", "File System"}, {"L", "Library"}, {"t", "Themes"},
			} {
				keys := prefix + shortcut.key
				gui.send(t, keys, "open "+shortcut.title)
				waitRealGUI(t, gui.g, gui.loop, keys+" opens "+shortcut.title, func() bool {
					if chapterViewPresent(gui.g, navigationmenu.Pane) || chapterViewPresent(gui.g, navigationmenu.Pane+"-frame") {
						return false
					}
					if shortcut.key == "c" {
						return chapterCurrentViewName(gui.g) == ChapterPane && r.Chapters().Open
					}
					if shortcut.key == "t" {
						return chapterCurrentViewName(gui.g) == ThemePickerPane && r.Themes().Open
					}
					return chapterCurrentViewName(gui.g) == OpenView && r.Books().Title == shortcut.title
				})
				gui.send(t, chapterModalEsc, "return to reader")
				waitRealGUI(t, gui.g, gui.loop, "reader focus", func() bool { return chapterCurrentViewName(gui.g) == readerRoute })
			}
		}
		gui.send(t, "l", "lowercase l toggles layout")
		if !realGUIUpdate(t, gui.g, gui.loop, "lowercase l", func() bool {
			return chapterCurrentViewName(gui.g) == readerRoute && !r.Books().Open
		}) {
			t.Fatal("lowercase l opened a dialog")
		}
	})
}

func TestNavigationMenuStopsNarrationRealGUI(t *testing.T) {
	runChapterModalCases(t, "^TestNavigationMenuStopsNarrationRealGUI$", func(t *testing.T) {
		r, saves := newChapterModalReader(t, []string{"First chapter", "Second chapter"}, true, 0)
		lateOffset := r.chapters[1].Offset
		starts := make(chan context.Context, 3)
		lateCallbacks := make(chan struct{}, 3)
		r.narration.Play = func(ctx context.Context, _ *piper.Playback, _ string, _ int,
			_ func() (tts.Sentence, bool), ready func(), highlight func(tts.Source), download piper.DownloadUI) error {
			ready()
			starts <- ctx
			<-ctx.Done()
			highlight(tts.Source{Span: tts.Span{Start: lateOffset, End: lateOffset + 1}})
			download.Confirm(ctx, 10<<20)
			lateCallbacks <- struct{}{}
			return nil
		}
		t.Cleanup(r.Close)
		gui := startChapterModalGUI(t, r)
		before := gui.waitSnapshot(t, r, saves, "reader is ready", func(s chapterModalSnapshot) bool { return s.currentView == readerRoute && s.totalPages > 2 })
		start := func() context.Context {
			t.Helper()
			gui.send(t, "s", "explicitly start playback")
			select {
			case ctx := <-starts:
				gui.waitSnapshot(t, r, saves, "playing in reader", func(s chapterModalSnapshot) bool { return s.narrationJobPresent && !s.narrationModal })
				return ctx
			case <-time.After(5 * time.Second):
				t.Fatal("playback did not start")
			}
			return nil
		}
		for _, key := range []string{"o", chapterModalEsc, "c"} {
			ctx := start()
			if paintedCells(t, gui)[0].Fg != termbox.Attribute(r.activeTheme().PageBorder) {
				t.Fatal("playback dimmed the reader")
			}
			if key == chapterModalEsc {
				gui.send(t, " ", "pause playback")
				gui.waitSnapshot(t, r, saves, "paused playback", func(s chapterModalSnapshot) bool { return s.narrationPaused })
				resizeChapterModalTerminal(t, gui, 15, 8, "reader too narrow for Navigation", readerRoute)
				gui.send(t, key, "try to open Navigation when it cannot fit")
				if ctx.Err() != nil {
					t.Fatal("an unsuccessful shortcut canceled playback")
				}
				resizeChapterModalTerminal(t, gui, 80, 24, "restore room for Navigation", readerRoute)
			}
			gui.send(t, key, "open Navigation during narration")
			select {
			case <-lateCallbacks:
			case <-time.After(5 * time.Second):
				t.Fatal("opening Navigation did not cancel playback")
			}
			assertStopped := func(s chapterModalSnapshot) {
				t.Helper()
				if s.narrationJobPresent || s.narrationDialogPresent || s.position != before.position || s.currentPage != before.currentPage || len(s.saves) != 0 {
					t.Fatalf("late narration callbacks changed reader state at offset %d, page %d, saves %v, narration job %v, prompt %v", s.position.Offset, s.currentPage, s.saves, s.narrationJobPresent, s.narrationDialogPresent)
				}
			}
			snap := gui.snapshot(t, r, saves, "late playback callbacks after opening Navigation")
			wantFocus := navigationmenu.Pane
			if key == "c" {
				wantFocus = ChapterPane
			}
			if snap.currentView != wantFocus || ctx.Err() == nil {
				t.Fatalf("opening Navigation left focus at %q, playback context error %v", snap.currentView, ctx.Err())
			}
			assertStopped(snap)
			gui.send(t, chapterModalEsc, "dismiss Navigation without restarting narration")
			assertStopped(gui.snapshot(t, r, saves, "after returning to reader"))
		}
		if ctx := start(); ctx.Err() != nil {
			t.Fatal("explicit restart was immediately canceled")
		}
	})
}

func TestNarrationPromptHandsOffToNavigationRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestNarrationPromptHandsOffToNavigationRealGUI", func(t *testing.T) {
		r, _ := newChapterModalReader(t, []string{"First chapter", "Second chapter"}, true, 0)
		stopped := make(chan error, 2)
		r.narration.Play = func(ctx context.Context, _ *piper.Playback, _ string, _ int,
			_ func() (tts.Sentence, bool), _ func(), _ func(tts.Source), download piper.DownloadUI) error {
			download.Confirm(ctx, 10<<20)
			stopped <- ctx.Err()
			return ctx.Err()
		}
		t.Cleanup(r.Close)
		gui := startChapterModalGUI(t, r)
		waitChapterModalInitialLayout(t, gui, r, "reader ready for narration")
		promptVisible := func() bool {
			return r.Narration().AwaitingDownload && chapterCurrentViewName(gui.g) == NarrationDialogView &&
				strings.Contains(realGUIFrameText(gui.g, NarrationDialogView), "Download 10.0 MiB for TTS?") &&
				!chapterViewPresent(gui.g, navigationmenu.Pane)
		}
		start := func() {
			t.Helper()
			gui.send(t, "s", "start narration and request confirmation")
			waitRealGUI(t, gui.g, gui.loop, "Speech resources prompt focused", promptVisible)
		}
		checkCancellation := func() {
			t.Helper()
			select {
			case err := <-stopped:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("narration ended with %v, want context cancellation", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("narration did not observe cancellation")
			}
		}
		start()
		prompt := paintedCells(t, gui)
		if prompt[0].Fg == termbox.Attribute(r.activeTheme().PageBorder) ||
			prompt[9*80+13].Fg != termbox.Attribute(r.activeTheme().FocusColor) {
			t.Fatal("narration prompt should dim the reader and retain its frame colors")
		}
		gui.send(t, "o", "press o while the download prompt owns input")
		if !realGUIUpdate(t, gui.g, gui.loop, "inspect unchanged prompt", promptVisible) {
			t.Fatal("o changed the active narration prompt")
		}
		gui.send(t, chapterModalEsc, "cancel only the download prompt")
		checkCancellation()
		waitRealGUI(t, gui.g, gui.loop, "prompt Escape returns to reader", func() bool {
			return chapterCurrentViewName(gui.g) == readerRoute && !r.Narration().Active &&
				!chapterViewPresent(gui.g, NarrationDialogView) && !chapterViewPresent(gui.g, navigationmenu.Pane)
		})

		start()
		gui.send(t, chapterModalEsc+"o", "cancel the download prompt and queue the reader shortcut")
		checkCancellation()
		waitRealGUI(t, gui.g, gui.loop, "queued o opens Navigation after prompt closes", func() bool {
			return chapterCurrentViewName(gui.g) == navigationmenu.Pane && !r.Narration().Active &&
				!chapterViewPresent(gui.g, NarrationDialogView)
		})
	})
}

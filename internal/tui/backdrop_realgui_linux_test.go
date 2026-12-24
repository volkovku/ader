//go:build linux

package tui

import (
	"os"
	"slices"
	"testing"

	"ader/internal/tui/ui"

	"github.com/nsf/termbox-go"
)

func TestThemeBackdropRealGUI(t *testing.T) {
	var ids []string
	for _, theme := range Themes {
		ids = append(ids, theme.ID)
	}
	runChapterModalCases(t, "^TestThemeBackdropRealGUI$", func(t *testing.T) {
		r, _ := newChapterModalReader(t, []string{"One"}, true, 0)
		r.themeIndex = ThemeIndexForID(os.Getenv(chapterModalCaseEnv))
		gui := startChapterModalGUI(t, r)
		waitChapterModalInitialLayout(t, gui, r, "reader")
		before := paintedCells(t, gui)
		gui.send(t, "o", "open Navigation")
		after := paintedCells(t, gui)
		// Read an exposed paragraph, not a heading or a margin.
		for i, cell := range before[:7*80] {
			if cell.Ch != 'f' || cell.Fg != termbox.Attribute(r.activeTheme().PageText) {
				continue
			}
			contrast := func(c termbox.Cell) int {
				fg, bg := ui.XtermPalette[c.Fg-1], ui.XtermPalette[c.Bg-1]
				diff := 2*(fg[0]-bg[0]) + 4*(fg[1]-bg[1]) + 3*(fg[2]-bg[2])
				return max(diff, -diff)
			}
			original, dimmed := contrast(cell), contrast(after[i])
			if dimmed*100 < original*35 || dimmed*100 > original*65 {
				t.Fatalf("paragraph contrast changed from %d to %d", original, dimmed)
			}
			if !slices.Equal(after, paintedCells(t, gui)) {
				t.Fatal("redraw changed the backdrop")
			}
			return
		}
		t.Fatal("no exposed paragraph")
	}, ids...)
}

func TestDialogBackdropRealGUI(t *testing.T) {
	runChapterModalCases(t, "^TestDialogBackdropRealGUI$", func(t *testing.T) {
		r, _ := newChapterModalReader(t, []string{"One", "Two", "Three", "Four"}, true, 0)
		theme := r.activeTheme()
		gui := startChapterModalGUI(t, r)
		waitChapterModalInitialLayout(t, gui, r, "reader")
		reader := paintedCells(t, gui)
		gui.send(t, "o", "open Navigation")
		dimmed := paintedCells(t, gui)[0]
		gui.send(t, chapterModalEsc, "return to reader")
		for _, key := range []string{"r", "f", "L", "c", "?"} {
			gui.send(t, key, "open "+key)
			cells := paintedCells(t, gui)
			if cells[0] != dimmed {
				t.Fatalf("%s reader border = %+v, want %+v", key, cells[0], dimmed)
			}
			if key != "?" && cells[3*80].Fg != termbox.Attribute(theme.FocusColor) {
				t.Fatalf("%s frame lost its original accent", key)
			}
			if key == "c" && (cells[10*80+1].Fg != termbox.Attribute(theme.FocusColor) ||
				cells[12*80+5].Bg != termbox.Attribute(theme.PageBackground)) {
				t.Fatal("Chapters preview lost its original colors")
			}
			if key == "c" || key == "f" {
				gui.send(t, "?", "open nested Help")
				help := paintedCells(t, gui)
				if help[0] != dimmed || help[3*80].Fg == cells[3*80].Fg {
					t.Fatal("Help should dim only the newly covered dialog")
				}
				gui.send(t, chapterModalEsc, "close nested Help")
				if !slices.Equal(cells, paintedCells(t, gui)) {
					t.Fatal("closing Help changed the underlying dialog")
				}
			}
			gui.send(t, chapterModalEsc, "dismiss "+key)
			if !slices.Equal(reader, paintedCells(t, gui)) {
				t.Fatalf("%s did not restore the reader", key)
			}
		}
		gui.send(t, "t"+chapterModalDown, "preview the next theme")
		preview := paintedCells(t, gui)
		next := Themes[ThemeIndexForID(theme.ID)+1]
		if preview[0].Fg != termbox.Attribute(next.PageBorder) || preview[0].Bg != termbox.Attribute(next.Background) {
			t.Fatal("Themes dimmed the live preview")
		}
		gui.send(t, "?", "open Help over Themes")
		help := paintedCells(t, gui)
		if help[0].Bg == preview[0].Bg || help[80+21].Fg == preview[80+21].Fg {
			t.Fatal("Help should dim the live preview and the picker")
		}
		gui.send(t, chapterModalEsc, "return to Themes")
		if !slices.Equal(preview, paintedCells(t, gui)) {
			t.Fatal("closing Help did not restore the live preview")
		}
	})
}

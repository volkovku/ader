package tui

import (
	"fmt"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
)

const helpView = "help"

func helpFits(width, height int) bool {
	return width >= 12 && height >= 4
}

func (r *reader) toggleHelp(g *gocui.Gui, v *gocui.View) error {
	if r.libraryScreen != nil {
		r.editLibraryScreen(0, '?', g)
		return nil
	}
	if modal := r.opener.libraryAdd; modal != nil {
		modal.edit(0, '?')
		return nil
	}
	if r.helpOpen {
		return r.closeHelp(g, v)
	}
	if helpFits(g.Size()) {
		r.helpOpen, r.helpTop = true, 0
	}
	return nil
}

func (r *reader) closeHelp(g *gocui.Gui, _ *gocui.View) error {
	r.helpOpen = false
	view := "status"
	switch {
	case r.themePicker != nil:
		view = themePickerView
	case r.opener.active:
		view = openView
	}
	if _, err := g.SetCurrentView(view); err != nil {
		return err
	}
	return deleteDialogPane(g, helpView)
}

func (r *reader) bindHelp(g *gocui.Gui) error {
	for _, binding := range []struct {
		key     gocui.Key
		handler func(*gocui.Gui, *gocui.View) error
	}{
		{gocui.KeyEsc, r.closeHelp},
		{gocui.KeyArrowUp, func(*gocui.Gui, *gocui.View) error { r.helpTop--; return nil }},
		{gocui.KeyArrowDown, func(*gocui.Gui, *gocui.View) error { r.helpTop++; return nil }},
	} {
		if err := g.SetKeybinding(helpView, binding.key, gocui.ModNone, binding.handler); err != nil {
			return err
		}
	}
	return nil
}

func (r *reader) helpContent() (string, []string) {
	if r.themePicker != nil {
		return "Themes", []string{"↑ / ↓      Preview theme", "Enter      Apply theme", "Esc        Cancel preview"}
	}
	if r.opener.active {
		var title string
		var keys []string
		switch r.opener.tab {
		case chaptersTab:
			title = "Chapters"
			if r.opener.chapters.searching {
				title = "Chapter search"
				keys = []string{"Enter        Search pattern", "Backspace    Delete character"}
			} else {
				keys = []string{"↑ / ↓        Select chapter", "Enter        Go to chapter", "/            Search chapters", "n / N        Next / previous match", "c            Browse from launch directory"}
			}
		case recentsTab:
			title = "Recents"
			keys = []string{"↑ / ↓        Select book", "Enter        Open book", "c            Browse from launch directory"}
		case filesTab:
			title = "File System"
			keys = []string{"↑ / ↓        Select entry", "Enter        Open entry", "a            Add directory as library", "Backspace    Parent directory", "c            Launch directory", "h            Home directory", "m            Toggle file labels"}
		case librariesTab:
			title = "Libraries"
			keys = []string{"↑ / ↓        Select library", "c            Browse from launch directory"}
		}
		if len(r.opener.tabs) > 1 {
			keys = append(keys, "Tab / ← / →  Switch tab")
		}
		return title, append(keys, "Esc          Close book dialog")
	}
	var keys []string
	if r.loaded {
		keys = append(keys, "j / → / PgDn    Next page or spread", "k / ← / PgUp    Previous page or spread")
		if r.narration.engine.Available() {
			keys = append(keys, "s               Read aloud / stop", "Space           Pause / resume speech", "Tab / Shift+Tab Next / previous phrase")
		}
	}
	return "Reader", append(keys, "o               Open book dialog", "l               Toggle page layout", "t               Choose theme", "q / Ctrl+C      Quit")
}

func (r *reader) drawHelp(g *gocui.Gui, theme Theme) error {
	if !r.helpOpen {
		return nil
	}
	title, keys := r.helpContent()
	w, h := g.Size()
	width, height := min(48, w), min(len(keys)+2, h)
	visible := height - 2
	r.helpTop = min(max(0, r.helpTop), len(keys)-visible)
	footer := " Esc / ? Close "
	if visible < len(keys) {
		footer += " ↑ / ↓ Scroll "
	}
	view, err := dialogPane(g, helpView, "[Help · "+title+"]", footer,
		(w-width)/2, (h-height)/2, width, height, theme.FooterText, theme.FooterBackground, theme.FocusColor)
	if err != nil {
		return err
	}
	for _, key := range keys[r.helpTop : r.helpTop+visible] {
		fmt.Fprintln(view, " "+paneCells(runewidth.Truncate(key, width-4, "…")))
	}
	_, err = g.SetCurrentView(helpView)
	return err
}

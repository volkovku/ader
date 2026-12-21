package tui

import (
	"fmt"
	"strings"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
)

const helpView = "help"

func helpFits(width, height int) bool {
	return width >= 12 && height >= 4
}

func (r *reader) helpFitsFor(width, height int) bool {
	if r.chapterModal != nil {
		return width >= chapterDialogMinWidth && height >= 4
	}
	return helpFits(width, height)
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
	if g != nil && r.helpFitsFor(g.Size()) {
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
	case r.chapterModal != nil:
		view = chapterView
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

type helpContentLayout struct {
	title   string
	keys    []string
	compact bool
	inner   int
}

func chapterHelpLayout(searching bool, width int) helpContentLayout {
	layout := helpContentLayout{title: "Chapters", keys: []string{
		"↑ / ↓        Select chapter",
		"Enter        Go to chapter",
		"/            Search chapters",
		"n / N        Next / previous match",
		"Esc          Close chapters",
	}}
	compactKeys := []string{
		"↑↓ Sel",
		"↵ Jump",
		"/ Find",
		"n Next",
		"N Prev",
		"Esc Close",
	}
	if searching {
		layout.title = "Chapter search"
		layout.keys = []string{
			"Enter        Search pattern",
			"Backspace    Delete character",
			"Esc          Close help",
		}
		compactKeys = []string{
			"↵ Find",
			"⌫ Del",
			"Esc Close",
		}
	}
	interior := max(1, width-2)
	fullInner := max(1, interior-1)
	fits := true
	for _, line := range layout.keys {
		if runewidth.StringWidth(line) > fullInner {
			fits = false
			break
		}
	}
	if fits {
		layout.inner = fullInner
		return layout
	}
	layout.keys = compactKeys
	layout.compact = true
	layout.inner = interior
	return layout
}

func (r *reader) helpContent() (string, []string) {
	return r.helpContentForWidth(48)
}

func (r *reader) helpContentForWidth(width int) (string, []string) {
	layout := r.helpContentLayoutForWidth(width)
	return layout.title, layout.keys
}

func (r *reader) helpContentLayoutForWidth(width int) helpContentLayout {
	if r.themePicker != nil {
		return helpContentLayout{title: "Themes", keys: []string{"↑ / ↓      Preview theme", "Enter      Apply theme", "Esc        Cancel preview"}, inner: width - 4}
	}
	if r.chapterModal != nil {
		return chapterHelpLayout(r.chapterModal.searching, width)
	}
	if r.opener.active {
		var title string
		var keys []string
		switch r.opener.tab {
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
		return helpContentLayout{title: title, keys: append(keys, "Esc          Close book dialog"), inner: width - 4}
	}
	var keys []string
	if r.loaded {
		keys = append(keys, "j / → / PgDn    Next page or spread", "k / ← / PgUp    Previous page or spread", "c               Open chapters", "v               Select visible text")
		if r.narration.engine.Available() {
			keys = append(keys, "s               Read aloud / stop", "Space           Pause / resume speech", "Tab / Shift+Tab Next / previous phrase")
		}
	}
	return helpContentLayout{title: "Reader", keys: append(keys, "o               Open book dialog", "l               Toggle page layout", "t               Choose theme", "q / Ctrl+C      Quit"), inner: width - 4}
}

func wrapHelpKey(key string, width int) []string {
	if width < 1 {
		return []string{key}
	}
	var rows []string
	line := ""
	for _, word := range strings.Fields(key) {
		candidate := word
		if line != "" {
			candidate = line + " " + word
		}
		if runewidth.StringWidth(candidate) <= width {
			line = candidate
			continue
		}
		if line != "" {
			rows = append(rows, line)
		}
		line = runewidth.Truncate(word, width, "")
	}
	if line != "" {
		rows = append(rows, line)
	}
	return rows
}

func (r *reader) drawHelp(g *gocui.Gui, theme Theme) error {
	if !r.helpOpen {
		return nil
	}
	w, h := g.Size()
	width := min(48, w)
	layout := r.helpContentLayoutForWidth(width)
	title, keys, compact, inner := layout.title, layout.keys, layout.compact, layout.inner
	rows := keys
	if compact {
		rows = nil
		for _, key := range keys {
			rows = append(rows, wrapHelpKey(key, inner)...)
		}
	}
	height := min(len(rows)+2, h)
	visible := height - 2
	r.helpTop = min(max(0, r.helpTop), len(rows)-visible)
	footer := " Esc / ? Close "
	if compact {
		footer = " ?/Esc"
	}
	if visible < len(rows) {
		footer += " ↑ / ↓ Scroll "
	}
	view, err := dialogPane(g, helpView, "[Help · "+title+"]", footer,
		(w-width)/2, (h-height)/2, width, height, theme.FooterText, theme.FooterBackground, theme.FocusColor)
	if err != nil {
		return err
	}
	for _, key := range rows[r.helpTop : r.helpTop+visible] {
		line := paneCells(runewidth.Truncate(key, inner, "…"))
		if !compact {
			line = " " + line
		}
		fmt.Fprintln(view, line)
	}
	_, err = g.SetCurrentView(helpView)
	return err
}

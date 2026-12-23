package help

import (
	"fmt"
	"strings"

	"ader/internal/tui/bookdialog"
	"ader/internal/tui/navigation"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
)

type HelpView struct {
	navigation.View
}

type Context struct {
	Themes, Chapters, ChapterSearch, Books bool
	BookTab                                bookdialog.BookTab
	MultipleBookTabs, Loaded, Narration    bool
}

const HelpPane = "help"

func HelpFits(width, height int) bool {
	return width >= 12 && height >= 4
}

type HelpContentLayout struct {
	Title   string
	Keys    []string
	Compact bool
	Inner   int
}

func ChapterHelpLayout(searching bool, width int) HelpContentLayout {
	layout := HelpContentLayout{Title: "Chapters", Keys: []string{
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
		layout.Title = "Chapter search"
		layout.Keys = []string{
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
	for _, line := range layout.Keys {
		if runewidth.StringWidth(line) > fullInner {
			fits = false
			break
		}
	}
	if fits {
		layout.Inner = fullInner
		return layout
	}
	layout.Keys = compactKeys
	layout.Compact = true
	layout.Inner = interior
	return layout
}

func (c Context) Layout(width int) HelpContentLayout {
	if c.Themes {
		return HelpContentLayout{Title: "Themes", Keys: []string{"↑ / ↓      Preview theme", "Enter      Apply theme", "Esc        Cancel preview"}, Inner: width - 4}
	}
	if c.Chapters {
		return ChapterHelpLayout(c.ChapterSearch, width)
	}
	if c.Books {
		var title string
		var keys []string
		switch c.BookTab {
		case bookdialog.RecentsTab:
			title = "Recents"
			keys = []string{"↑ / ↓        Select book", "Enter        Open book", "c            Browse from launch directory"}
		case bookdialog.FilesTab:
			title = "File System"
			keys = []string{"↑ / ↓        Select entry", "Enter        Open entry", "a            Add directory as library", "Backspace    Parent directory", "c            Launch directory", "h            Home directory", "m            Toggle file labels"}
		case bookdialog.LibrariesTab:
			title = "Libraries"
			keys = []string{"↑ / ↓        Select library", "c            Browse from launch directory"}
		}
		if c.MultipleBookTabs {
			keys = append(keys, "Tab / ← / →  Switch tab")
		}
		return HelpContentLayout{Title: title, Keys: append(keys, "Esc          Close book dialog"), Inner: width - 4}
	}
	var keys []string
	if c.Loaded {
		keys = append(keys, "j / → / PgDn    Next page or spread", "k / ← / PgUp    Previous page or spread", "c               Open chapters", "v               Select visible text", "t in selection  Translate selected text")
		keys = append(keys, "Shift+T in selection  Open Google Translate")
		if c.Narration {
			keys = append(keys, "s               Read aloud / stop", "Space           Pause / resume speech", "Tab / Shift+Tab Next / previous phrase")
		}
	}
	return HelpContentLayout{Title: "Reader", Keys: append(keys, "o               Open book dialog", "l               Toggle page layout", "t               Choose theme", "q / Ctrl+C      Quit"), Inner: width - 4}
}

func WrapHelpKey(key string, width int) []string {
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

func (v HelpView) Draw(g *gocui.Gui, theme ui.Theme, r *HelpPresenter, context Context) error {
	if !r.HelpOpen {
		return nil
	}
	w, h := g.Size()
	width := min(48, w)
	layout := context.Layout(width)
	title, keys, compact, inner := layout.Title, layout.Keys, layout.Compact, layout.Inner
	rows := keys
	if compact {
		rows = nil
		for _, key := range keys {
			rows = append(rows, WrapHelpKey(key, inner)...)
		}
	}
	height := min(len(rows)+2, h)
	visible := height - 2
	r.HelpTop = min(max(0, r.HelpTop), len(rows)-visible)
	footer := " Esc / ? Close "
	if compact {
		footer = " ?/Esc"
	}
	if visible < len(rows) {
		footer += " ↑ / ↓ Scroll "
	}
	view, err := ui.DialogPane(g, HelpPane, "[Help · "+title+"]", footer,
		(w-width)/2, (h-height)/2, width, height, theme.FooterText, theme.FooterBackground, theme.FocusColor)
	if err != nil {
		return err
	}
	for _, key := range rows[r.HelpTop : r.HelpTop+visible] {
		line := ui.PaneCells(runewidth.Truncate(key, inner, "…"))
		if !compact {
			line = " " + line
		}
		fmt.Fprintln(view, line)
	}
	_, err = g.SetCurrentView(HelpPane)
	return err
}

func (v HelpView) Bind(bind ui.Bind, input func(*gocui.Gui, HelpAction) error) error {
	return ui.BindActions(bind, HelpPane, input, []ui.KeyAction[HelpAction]{
		{Key: gocui.KeyEsc, Action: DismissHelp},
		{Key: gocui.KeyArrowUp, Action: ScrollHelpUp},
		{Key: gocui.KeyArrowDown, Action: ScrollHelpDown},
	})
}

func (v HelpView) BindToggle(bind ui.Bind, toggle func(*gocui.Gui, *gocui.View) error) error {
	return bind("", '?', gocui.ModNone, toggle)
}
